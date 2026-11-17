package mail

import "testing"

func TestHTMLToText(t *testing.T) {
	tests := []struct {
		name, html, want string
	}{
		{"paragraphs", "<h1>Heading</h1><p>Hello <strong>world</strong>.</p><p>Next<br>line.</p>", "Heading\n\nHello world.\n\nNext\nline."},
		{"whitespace", "<p> Hello\n <b> world </b> &amp;\t friends&nbsp;! </p>", "Hello world & friends !"},
		{"hidden junk", "<head><title>Title</title></head><style>bad</style><p>Visible</p><script>bad()</script><div hidden>hidden</div><div aria-hidden=true>hidden</div><div style='display: none !important'>hidden</div><div style='visibility: hidden'>hidden</div><span style='mso-hide:all'>hidden</span>", "Visible"},
		{"lists", "<ul><li>One</li><li>Two</li></ul><ol start=3><li>Three</li><li>Four</li></ol>", "- One\n- Two\n\n3. Three\n4. Four"},
		{"paragraph list items", "<ul><li><p>One</p></li><li><div>Two</div><p>Details</p></li></ul>", "- One\n- Two\n\n  Details"},
		{"nested lists", "<ul><li>Parent<ul><li>Child</li></ul></li><li>Next</li></ul>", "- Parent\n\n  - Child\n- Next"},
		{"quotes", "<p>Reply</p><blockquote><p>Original</p><p>Message</p></blockquote>", "Reply\n\n> Original\n>\n> Message"},
		{"links", "<p>Read <a href='https://example.com'>the report</a>. <a href='mailto:me@example.com'>me@example.com</a></p>", "Read the report (https://example.com). me@example.com"},
		{"unsafe and local links", "<a href='javascript:alert(1)'>Label</a> <a href='file:///private'>Local</a> <a href='#footer'>Footer</a>", "Label Local Footer"},
		{"images", "<p><img alt='Chart summary' src='https://example.com/chart.png'></p><img width=1 height=1 alt=tracking src='https://example.com/pixel'>", "Chart summary"},
		{"linked tracking images", "<p>Body</p><a href='https://example.com/track'><img width=1 height=1 alt=tracking></a>", "Body"},
		{"table", "<table><tr><th>Name</th><th>Status</th></tr><tr><td>Ada</td><td>Ready</td></tr></table>", "Name Status\nAda Ready"},
		{"preformatted", "<pre>one\n  two\nthree</pre>", "one\n  two\nthree"},
		{"preformatted invisible junk", "<pre>one\ufffc\n  t\u200bw\u2060o\ufeff\n\tth\u00adr\aee</pre>", "one\n  two\n\tthree"},
		{"invisible characters", "<p>A\u200bB\u2060C\ufeffD\u00adE\ufffcF</p>", "ABCDEF"},
		{"meaningful Unicode", "<p>👩\u200d💻 ✈\ufe0f فارسی\u200cمتن</p>", "👩\u200d💻 ✈\ufe0f فارسی\u200cمتن"},
		{"malformed HTML", "<p>First<p>Second", "First\n\nSecond"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := htmlToText(tt.html); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
