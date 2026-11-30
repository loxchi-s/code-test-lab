package patchvalidator

import (
	"strings"
	"testing"
)

func TestParseEnvelopePreservesExactPayload(t *testing.T) {
	input := "<old>\nfunc old() {\n\treturn nil\n}\n</old>\n<new>\nfunc new() {\n\treturn err\n}\n</new>\n"
	got, err := ParseEnvelope(input)
	if err != nil {
		t.Fatal(err)
	}
	wantOld := "func old() {\n\treturn nil\n}\n"
	wantNew := "func new() {\n\treturn err\n}\n"
	if got.Old != wantOld || got.New != wantNew {
		t.Fatalf("payload changed:\nold=%q\nnew=%q", got.Old, got.New)
	}
}

func TestParseEnvelopeAcceptsNoFinalNewline(t *testing.T) {
	got, err := ParseEnvelope("<old>\nold code\n</old>\n<new>\nnew code\n</new>")
	if err != nil {
		t.Fatal(err)
	}
	if got.Old != "old code" || got.New != "new code" {
		t.Fatalf("unexpected patch: %+v", got)
	}
}

func TestParseEnvelopeRejectsInvalidContracts(t *testing.T) {
	cases := map[string]string{
		"markdown":      "fence\n<old>\na\n</old>\n<new>\nb\n</new>\nfence",
		"prefix":        "explanation\n<old>\na\n</old>\n<new>\nb\n</new>",
		"duplicate old": "<old>\na\n<old>\nx\n</old>\n<new>\nb\n</new>",
		"duplicate new": "<old>\na\n</old>\n<new>\nb\n<new>\nx\n</new>",
		"wrong order":   "<old>\na\n<new>\nb\n</new>\n</old>",
		"trailing text": "<old>\na\n</old>\n<new>\nb\n</new>\nextra",
		"empty old":     "<old>\n</old>\n<new>\nb\n</new>",
		"empty new":     "<old>\na\n</old>\n<new>\n</new>",
		"no-op":         "<old>\nsame\n</old>\n<new>\nsame\n</new>",
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseEnvelope(input); err == nil {
				t.Fatal("expected invalid envelope to be rejected")
			}
		})
	}
}

func TestParseEnvelopeRejectsOversizedResponse(t *testing.T) {
	input := "<old>\n" + strings.Repeat("x", maxEnvelopeBytes) + "\n</old>\n<new>\ny\n</new>"
	if _, err := ParseEnvelope(input); err == nil {
		t.Fatal("expected oversized envelope to be rejected")
	}
}

func TestParseEnvelopeRejectsInvalidUTF8(t *testing.T) {
	input := string([]byte{'<', 'o', 'l', 'd', '>', '\n', 0xff})
	if _, err := ParseEnvelope(input); err == nil {
		t.Fatal("expected invalid UTF-8 to be rejected")
	}
}
