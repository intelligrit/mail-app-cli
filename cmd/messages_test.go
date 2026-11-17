package cmd

import "testing"

func TestContentFormat(t *testing.T) {
	previous := msgContentFormat
	t.Cleanup(func() { msgContentFormat = previous })
	for _, format := range []string{"auto", "mail", "invalid"} {
		t.Run(format, func(t *testing.T) {
			msgContentFormat = format
			client, err := newContentClient()
			if format == "invalid" {
				if err == nil {
					t.Fatal("expected invalid format to be rejected before contacting Mail")
				}
				return
			}
			if err != nil || client.UseMailContent != (format == "mail") {
				t.Fatalf("format %q: client %+v, error %v", format, client, err)
			}
		})
	}
}
