package validate

import (
	"strings"
	"testing"
)

func TestID(t *testing.T) {
	tests := []struct {
		name string
		id   string
		want bool
	}{
		{name: "simple", id: "abc123", want: true},
		{name: "single char", id: "a", want: true},
		{name: "underscore and dash", id: "item_1-A", want: true},
		{name: "max length 64", id: strings.Repeat("a", 64), want: true},
		{name: "empty", id: "", want: false},
		{name: "too long 65", id: strings.Repeat("a", 65), want: false},
		{name: "space", id: "bad id", want: false},
		{name: "slash", id: "a/b", want: false},
		{name: "dot", id: "a.b", want: false},
		{name: "colon", id: "a:b", want: false},
		{name: "trailing newline", id: "abc\n", want: false},
		{name: "non-ascii", id: "café", want: false},
		{name: "path traversal", id: "../admin", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ID(tc.id); got != tc.want {
				t.Errorf("ID(%q) = %v, want %v", tc.id, got, tc.want)
			}
		})
	}
}
