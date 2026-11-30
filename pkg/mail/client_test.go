package mail

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAttachmentEnumeration(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("JXA requires macOS")
	}
	dir := t.TempDir()
	shim := "#!/bin/sh\nexec /usr/bin/osascript -l JavaScript -e \"(function() {\n$MAIL_APP_TEST_PREFIX\n$4\nreturn JSON.stringify(result);\n})();\"\n"
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(shim), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, kind := range []string{
		"valid", "empty", "optional-mime", "second-name", "second-size",
		"collection", "missing-message", "missing-mailbox", "account",
	} {
		t.Run(kind, func(t *testing.T) {
			// Shadow Application so the generated JXA cannot access real mail.
			t.Setenv("MAIL_APP_TEST_PREFIX", fmt.Sprintf(`
function Application(name) {
    const kind = '%s';
    const fail = () => { throw new Error('PRIVATE message and account data'); };
    const attachments = [0, 1].map(i => ({
        name: () => { if (kind === 'second-name' && i === 1) fail(); return (i+1) + '-1.jpg'; },
        fileSize: () => { if (kind === 'second-size' && i === 1) fail(); return 100+i; },
        mimeType: () => { if (kind === 'optional-mime') fail(); return 'image/jpeg'; }
    }));
    const msg = {
        id: () => { if (kind === 'missing-message') fail(); return 42; },
        mailAttachments: () => { if (kind === 'collection') fail(); return kind === 'empty' ? [] : attachments; }
    };
    const mbox = {messages: {byId: () => msg}};
    const acc = {mailboxes: {
        name: () => kind === 'missing-mailbox' ? [] : ['INBOX'],
        at: () => mbox
    }};
    return {accounts: {byName: () => { if (kind === 'account') fail(); return acc; }}};
}
`, kind))
			attachments, err := NewClient().GetAttachmentsJSON("Fixture", "INBOX", "42")
			switch kind {
			case "valid", "optional-mime":
				if err != nil || len(attachments) != 2 {
					t.Fatalf("attachments: %+v, error: %v", attachments, err)
				}
				for i, attachment := range attachments {
					mime := "image/jpeg"
					if kind == "optional-mime" {
						mime = "unknown"
					}
					if attachment.Name != fmt.Sprintf("%d-1.jpg", i+1) || attachment.FileSize != 100+i || attachment.MimeType != mime {
						t.Errorf("attachment %d: %+v", i, attachment)
					}
				}
			case "empty":
				if err != nil || attachments == nil || len(attachments) != 0 {
					t.Fatalf("genuine empty list: %+v, error: %v", attachments, err)
				}
			default:
				if err == nil || attachments != nil {
					t.Fatalf("incomplete enumeration succeeded: %+v, error: %v", attachments, err)
				}
				if !strings.Contains(err.Error(), "attachment enumeration failed") || strings.Contains(err.Error(), "PRIVATE") {
					t.Fatalf("unexpected diagnostic: %v", err)
				}
			}
		})
	}
}

func TestResolveMoveMailbox(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("JXA requires macOS")
	}
	script := jsResolveMailbox + `
function account(id) { return {id: function() { return id; }}; }
function box(id, name) {
    return {account: function() { return account(id); }, name: function() { return name; }};
}
const first = box('a', 'Spam');
const second = box('b', 'Junk Email');
const mail = {junkMailbox: function() {
    return {mailboxes: function() { return [first, second]; }};
}};
function check(value, message) { if (!value) throw new Error(message); }
check(resolveMoveMailbox(mail, account('b'), '@junk') === second, 'wrong account');
check(resolveMoveMailbox(mail, account('a'), '@junk') === first, 'Spam not resolved');
check(resolveMoveMailbox(mail, account('missing'), '@junk') === null, 'must not use another account');
const literal = box('b', 'Junk');
const acc = {mailboxes: {
    name: function() { return ['Junk']; },
    at: function() { return literal; }
}};
check(resolveMoveMailbox(mail, acc, 'Junk') === literal, 'literal names must be preserved');
check(resolveMoveMailbox(mail, {mailboxes: {name: function() { return []; }}}, 'Missing') === null,
      'missing literal folder');
'passed';
`
	out, err := exec.Command("osascript", "-l", "JavaScript", "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("resolver checks failed: %v: %s", err, out)
	}
}
