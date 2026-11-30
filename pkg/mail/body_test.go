package mail

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestHTMLBody(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{"html", "Content-Type: text/html; charset=utf-8\r\n\r\n<p>Hello ✓</p>", "<p>Hello ✓</p>"},
		{"plain", "Content-Type: text/plain\n\n<p>Literal HTML in plain text</p>", ""},
		{"no MIME type", "Subject: Plain\n\nOrdinary text", ""},
		{"malformed", "not a MIME message", ""},
		{"invalid content type", "Content-Type: ;\n\n<p>Bad</p>", ""},
		{"base64", "Content-Type: text/html\nContent-Transfer-Encoding: base64\n\n" + base64.StdEncoding.EncodeToString([]byte("<p>Café</p>")), "<p>Café</p>"},
		{"quoted printable and charset", "Content-Type: text/html; charset=windows-1252\nContent-Transfer-Encoding: quoted-printable\n\n<p>Caf=E9 =97 hello</p>", "<p>Café — hello</p>"},
		{"HTML charset", "Content-Type: text/html\n\n<meta charset=windows-1252><p>Caf\xe9</p>", "<meta charset=windows-1252><p>Café</p>"},
		{"unknown charset", "Content-Type: text/html; charset=not-a-charset\n\n<p>Bad</p>", ""},
		{"broken base64", "Content-Type: text/html\nContent-Transfer-Encoding: base64\n\n%broken", ""},
		{"attachment", "Content-Type: text/html\nContent-Disposition: attachment; filename=receipt.html\n\n<p>Receipt</p>", ""},
		{"inline document", "Content-Type: text/html; name=receipt.html\n\n<p>Receipt</p>", ""},
		{"forwarded email", "Content-Type: message/rfc822\n\nContent-Type: text/html\n\n<p>Forwarded</p>", ""},
		{"alternative", "Content-Type: multipart/alternative; boundary=x\n\n--x\nContent-Type: text/plain\n\nFlat text\n--x\nContent-Type: text/html\n\n<p>Better text</p>\n--x--", "<p>Better text</p>"},
		{"plain body then inline HTML", "Content-Type: multipart/mixed; boundary=x\n\n--x\nContent-Type: text/plain\n\nBody\n--x\nContent-Type: text/html\n\n<p>Separate document</p>\n--x--", ""},
		{"attachment then body", "Content-Type: multipart/mixed; boundary=x\n\n--x\nContent-Type: text/html\nContent-Disposition: attachment\n\n<p>Attachment</p>\n--x\nContent-Type: text/html\n\n<p>Body</p>\n--x--", "<p>Body</p>"},
		{"related root", "Content-Type: multipart/related; boundary=x; start=\"<root>\"\n\n--x\nContent-Type: image/png\nContent-ID: <image>\n\nimage bytes\n--x\nContent-Type: text/html\nContent-ID: <root>\n\n<p>Body</p>\n--x--", "<p>Body</p>"},
		{"nested alternative", "Content-Type: multipart/mixed; boundary=x\n\n--x\nContent-Type: multipart/alternative; boundary=y\n\n--y\nContent-Type: text/plain\n\nFlat\n--y\nContent-Type: multipart/related; boundary=z\n\n--z\nContent-Type: text/html\n\n<p>Nested</p>\n--z\nContent-Type: image/png\n\nimage\n--z--\n--y--\n--x--", "<p>Nested</p>"},
		{"oversized", "Content-Type: text/html\n\n" + strings.Repeat("x", maxBodyBytes), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := htmlBody(tt.source); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMessageContentFallback(t *testing.T) {
	for _, source := range []string{
		"", "bad source", "Content-Type: text/plain\n\nPlain body",
		"Content-Type: text/html\n\n<style>p {color: red}</style>",
		"Content-Type: text/html\nContent-Transfer-Encoding: base64\n\n!",
	} {
		r := messageBodyResult{Message: Message{ID: "42", Content: " Original\n\ntext\t "}, Source: source}
		if got := r.message(); got.Content != r.Content {
			t.Errorf("fallback changed plain text: %q", got.Content)
		}
	}
}

func TestDecodeHTMLMessages(t *testing.T) {
	input := `[{"id":"42","subject":"Test","content":"Flattened", "_source":"Content-Type: text/html\n\n<h1>Heading</h1><p>First.</p><p>Second.</p>"}]`
	messages, err := decodeMessages(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Content != "Heading\n\nFirst.\n\nSecond." || messages[0].ID != "42" {
		t.Fatalf("unexpected messages: %+v", messages)
	}
	output, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(output), "source") || strings.Contains(string(output), "text/html") {
		t.Fatalf("raw MIME leaked to output: %s", output)
	}
}

func TestReadMessageBodyJXA(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("JXA requires macOS")
	}
	script := jsReadMessageBody + `
let sourceReads = 0;
const msg = {content: () => 'Plain', source: () => { sourceReads++; return 'HTML source'; }};
function check(value, message) { if (!value) throw new Error(message); }
const legacy = readMessageBody(msg, true);
check(legacy.content === 'Plain' && legacy.source === '', 'legacy content');
check(sourceReads === 0, 'legacy must not fetch source');
const auto = readMessageBody(msg, false);
check(auto.content === 'Plain' && auto.source === 'HTML source', 'auto body');
check(sourceReads === 1, 'auto source');
const unavailable = readMessageBody({content: () => 'Fallback', source: () => { throw 'unavailable'; }}, false);
check(unavailable.content === 'Fallback' && unavailable.source === '', 'source failure fallback');
'passed';
`
	if out, err := exec.Command("osascript", "-l", "JavaScript", "-e", script).CombinedOutput(); err != nil {
		t.Fatalf("body checks failed: %v: %s", err, out)
	}
}

// Exercise the generated list/show JXA and Go decoding together, using a fake
// Application('Mail') so the test never opens Mail or reads personal messages.
func TestClientBodyRendering(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("JXA requires macOS")
	}
	dir := t.TempDir()
	shim := "#!/bin/sh\nexec /usr/bin/osascript -l JavaScript -e \"(function() {\n$MAIL_APP_TEST_PREFIX\n$4\nreturn JSON.stringify(result);\n})();\"\n"
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(shim), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, tt := range []struct {
		name     string
		legacy   bool
		withBody bool
		source   string
		want     string
		noDate   bool
	}{
		{"html default", false, true, "Content-Type: text/html\n\n<h1>Heading</h1><p>Body</p>", "Heading\n\nBody", false},
		{"plain fallback", false, true, "Content-Type: text/plain\n\nPlain", "Mail text\nunchanged", false},
		{"legacy override", true, true, "Content-Type: text/html\n\n<p>HTML</p>", "Mail text\nunchanged", false},
		{"metadata only", false, false, "", "", false},
		{"missing received date", false, false, "", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sourceJSON, _ := json.Marshal(tt.source)
			prefix := fmt.Sprintf(`
function Application(name) {
    const msg = {
        content: () => { if (!%t) throw 'body must not be read'; return 'Mail text\nunchanged'; },
        source: () => %s,
        toRecipients: () => [], ccRecipients: () => [], bccRecipients: () => []
    };
    const props = {id: 42, subject: 'Subject', sender: 'Sender', messageId: '<42>',
        dateReceived: %t ? null : new Date('2026-01-01'), dateSent: new Date('2026-01-01'),
        readStatus: false, flaggedStatus: false, deletedStatus: false,
        messageSize: 100, allHeaders: 'In-Reply-To: <parent>'};
    const messages = {length: 1, byId: () => msg};
    for (const key of Object.keys(props)) {
        msg[key] = () => props[key];
        messages[key] = () => [props[key]];
    }
    const mbox = {name: () => 'INBOX', messages: messages};
    const acc = {name: () => 'Fixture', mailboxes: {name: () => ['INBOX'], at: () => mbox}};
    return {accounts: {byName: () => acc}};
}
`, tt.withBody, sourceJSON, tt.noDate)
			t.Setenv("MAIL_APP_TEST_PREFIX", prefix)
			client := NewClient()
			client.UseMailContent = tt.legacy
			messages, err := client.GetMessagesJSON("Fixture", "INBOX", 1, 0, false, false, tt.withBody, true, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(messages) != 1 || messages[0].Content != tt.want || messages[0].InReplyTo != "<parent>" {
				t.Fatalf("list: %+v", messages)
			}
			if tt.noDate && messages[0].DateReceived != "" {
				t.Fatalf("missing received date was invented: %q", messages[0].DateReceived)
			}
			if tt.withBody {
				message, err := client.GetMessageDetailsJSON("Fixture", "INBOX", "42")
				if err != nil {
					t.Fatal(err)
				}
				if message.Content != tt.want || message.InReplyTo != "<parent>" {
					t.Fatalf("show: %+v", message)
				}
			}
		})
	}
}
