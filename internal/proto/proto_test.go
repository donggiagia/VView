package proto

import "testing"

func TestParseID(t *testing.T) {
	for _, s := range []string{"123456789", "123 456 789", "123-456-789", " 123.456.789\n"} {
		if got, err := ParseID(s); err != nil || got != "123456789" {
			t.Errorf("ParseID(%q) = %q, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "12345678", "1234567890", "abc", "12345678a"} {
		if _, err := ParseID(s); err == nil {
			t.Errorf("ParseID(%q) should fail", s)
		}
	}
	if FormatID("123456789") != "123 456 789" {
		t.Error("FormatID")
	}
}
