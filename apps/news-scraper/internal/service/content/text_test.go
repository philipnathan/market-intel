package content

import "testing"

func TestHTMLToText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "plain text", input: "Halo dunia", want: "Halo dunia"},
		{name: "paragraphs", input: "<p>Satu</p><p>Dua</p>", want: "Satu\n\nDua"},
		{name: "line break", input: "Satu<br>Dua", want: "Satu\nDua"},
		{name: "inline markup", input: "<p>Halo <strong>dunia</strong></p>", want: "Halo dunia"},
		{name: "entities", input: "<p>&amp; &lt;tag&gt;</p>", want: "& <tag>"},
		{name: "script", input: "<script>bad</script><p>Baik</p>", want: "Baik"},
		{name: "style", input: "<style>.x { color: red; }</style><p>Baik</p>", want: "Baik"},
		{name: "noscript", input: "<noscript>bad</noscript><p>Baik</p>", want: "Baik"},
		{name: "template", input: "<template>bad</template><p>Baik</p>", want: "Baik"},
		{name: "svg", input: "<svg><text>bad</text></svg><p>Baik</p>", want: "Baik"},
		{name: "comment", input: "<!-- bad --><p>Baik</p>", want: "Baik"},
		{name: "list", input: "<ul><li>Satu</li><li>Dua</li></ul>", want: "Satu\n\nDua"},
		{name: "non breaking space", input: "a\u00a0b", want: "a b"},
		{name: "head", input: "<head><title>Judul</title></head><body><p>Isi</p></body>", want: "Isi"},
		{name: "empty", input: "", want: ""},
		{name: "malformed", input: "<p>Satu<p>Dua", want: "Satu\n\nDua"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := htmlToText(tt.input); got != tt.want {
				t.Fatalf("htmlToText(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestNormalizeText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: ""},
		{name: "spaces and tabs", input: "  a \t b  ", want: "a b"},
		{name: "blank lines", input: "a\n\n\n\nb", want: "a\n\nb"},
		{name: "crlf", input: "a\r\nb", want: "a\nb"},
		{name: "non breaking space", input: "a\u00a0b", want: "a b"},
		{name: "trailing spaces per line", input: "a   \nb  ", want: "a\nb"},
		{name: "paragraphs", input: "a\n\nb", want: "a\n\nb"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := normalizeText(tt.input); got != tt.want {
				t.Fatalf("normalizeText(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
