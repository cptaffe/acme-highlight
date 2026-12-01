package anchor

import (
	"testing"
)

// ---- Encode / Decode round-trips ----

func TestEncodeDecode_Short(t *testing.T) {
	a := Anchor{
		Style:     "h",
		TextStart: "hello world",
	}
	enc := Encode(a)
	got, err := Decode(enc)
	if err != nil {
		t.Fatalf("Decode(%q): %v", enc, err)
	}
	if got.Style != a.Style || got.TextStart != a.TextStart {
		t.Errorf("round-trip mismatch: want %+v, got %+v", a, got)
	}
}

func TestEncodeDecode_WithContext(t *testing.T) {
	a := Anchor{
		Style:     "h",
		Prefix:    "before the ",
		TextStart: "match",
		Suffix:    " after",
	}
	enc := Encode(a)
	got, err := Decode(enc)
	if err != nil {
		t.Fatalf("Decode(%q): %v", enc, err)
	}
	if got.Prefix != a.Prefix || got.TextStart != a.TextStart || got.Suffix != a.Suffix {
		t.Errorf("round-trip mismatch: want %+v, got %+v", a, got)
	}
}

func TestEncodeDecode_Long(t *testing.T) {
	a := Anchor{
		Style:     "h",
		TextStart: "first part",
		TextEnd:   "last part",
	}
	enc := Encode(a)
	got, err := Decode(enc)
	if err != nil {
		t.Fatalf("Decode(%q): %v", enc, err)
	}
	if got.TextStart != a.TextStart || got.TextEnd != a.TextEnd {
		t.Errorf("round-trip mismatch: want %+v, got %+v", a, got)
	}
}

func TestEncodeDecode_EscapedComma(t *testing.T) {
	a := Anchor{Style: "h", TextStart: "a,b"}
	enc := Encode(a)
	got, err := Decode(enc)
	if err != nil {
		t.Fatalf("Decode(%q): %v", enc, err)
	}
	if got.TextStart != "a,b" {
		t.Errorf("want textStart %q, got %q", "a,b", got.TextStart)
	}
}

func TestEncodeDecode_EscapedBackslash(t *testing.T) {
	a := Anchor{Style: "h", TextStart: `a\b`}
	enc := Encode(a)
	got, err := Decode(enc)
	if err != nil {
		t.Fatalf("Decode(%q): %v", enc, err)
	}
	if got.TextStart != `a\b` {
		t.Errorf("want textStart %q, got %q", `a\b`, got.TextStart)
	}
}

func TestEncodeDecode_EscapedNewline(t *testing.T) {
	a := Anchor{Style: "h", TextStart: "a\nb"}
	enc := Encode(a)
	got, err := Decode(enc)
	if err != nil {
		t.Fatalf("Decode(%q): %v", enc, err)
	}
	if got.TextStart != "a\nb" {
		t.Errorf("want textStart %q, got %q", "a\nb", got.TextStart)
	}
}

func TestEncodeDecode_HyphenNotEscaped(t *testing.T) {
	// A bare hyphen is NOT a structural delimiter; it must pass through as-is.
	a := Anchor{Style: "h", TextStart: "foo-bar"}
	enc := Encode(a)
	got, err := Decode(enc)
	if err != nil {
		t.Fatalf("Decode(%q): %v", enc, err)
	}
	if got.TextStart != "foo-bar" {
		t.Errorf("want textStart %q, got %q", "foo-bar", got.TextStart)
	}
}

func TestEncodeDecode_HyphenBeforeCommaInContent(t *testing.T) {
	// A literal "-," in content must NOT be treated as the prefix delimiter.
	// Encode escapes the comma, so the stored form is "-\,".
	a := Anchor{Style: "h", TextStart: "a-,b"}
	enc := Encode(a)
	got, err := Decode(enc)
	if err != nil {
		t.Fatalf("Decode(%q): %v", enc, err)
	}
	if got.TextStart != "a-,b" {
		t.Errorf("want textStart %q, got %q", "a-,b", got.TextStart)
	}
}

func TestEncodeDecode_Tab(t *testing.T) {
	// Tabs are not special and pass through unescaped.
	a := Anchor{Style: "h", TextStart: "a\tb"}
	enc := Encode(a)
	got, err := Decode(enc)
	if err != nil {
		t.Fatalf("Decode(%q): %v", enc, err)
	}
	if got.TextStart != "a\tb" {
		t.Errorf("want textStart %q, got %q", "a\tb", got.TextStart)
	}
}

// ---- Decode positional form ----

func TestDecode_Positional(t *testing.T) {
	a, err := Decode("h 10 42")
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if a.Style != "h" || a.Q0 != 10 || a.Q1 != 42 || !a.Resolved {
		t.Errorf("unexpected anchor: %+v", a)
	}
}

// ---- Resolve ----

func TestResolve_ShortSpan_FullContext(t *testing.T) {
	body := []byte("the quick brown fox jumps over the lazy dog")
	a := Anchor{
		Style:     "h",
		Prefix:    "the quick ",
		TextStart: "brown fox",
		Suffix:    " jumps",
	}
	if !Resolve(body, &a) {
		t.Fatal("Resolve returned false")
	}
	if a.Q0 != 10 || a.Q1 != 19 {
		t.Errorf("want Q0=10 Q1=19, got Q0=%d Q1=%d", a.Q0, a.Q1)
	}
}

func TestResolve_ShortSpan_TextOnly(t *testing.T) {
	body := []byte("the quick brown fox jumps over the lazy dog")
	a := Anchor{
		Style:     "h",
		TextStart: "lazy dog",
	}
	if !Resolve(body, &a) {
		t.Fatal("Resolve returned false")
	}
	if a.Q0 != 35 || a.Q1 != 43 {
		t.Errorf("want Q0=35 Q1=43, got Q0=%d Q1=%d", a.Q0, a.Q1)
	}
}

func TestResolve_MultiMatch_Fails(t *testing.T) {
	body := []byte("foo foo foo")
	a := Anchor{Style: "h", TextStart: "foo"}
	if Resolve(body, &a) {
		t.Error("Resolve should fail when there are multiple matches with no context")
	}
}

func TestResolve_NotFound(t *testing.T) {
	body := []byte("hello world")
	a := Anchor{Style: "h", TextStart: "foobar"}
	if Resolve(body, &a) {
		t.Error("Resolve should fail when text not found")
	}
}

func TestResolve_ShrinkingContext(t *testing.T) {
	// "brown fox" appears twice; with full context it's unique.
	body := []byte("quick brown fox slow brown fox")
	a := Anchor{
		Style:     "h",
		Prefix:    "quick ",
		TextStart: "brown fox",
	}
	if !Resolve(body, &a) {
		t.Fatal("Resolve returned false")
	}
	if a.Q0 != 6 || a.Q1 != 15 {
		t.Errorf("want Q0=6 Q1=15, got Q0=%d Q1=%d", a.Q0, a.Q1)
	}
}

func TestResolve_LongSpan(t *testing.T) {
	body := []byte("start middle middle middle middle middle middle end")
	a := Anchor{
		Style:     "h",
		TextStart: "start",
		TextEnd:   "end",
	}
	if !Resolve(body, &a) {
		t.Fatal("Resolve returned false")
	}
	if a.Q0 != 0 || a.Q1 != len([]rune(string(body))) {
		t.Errorf("unexpected Q0=%d Q1=%d", a.Q0, a.Q1)
	}
}

// ---- ToURL / FromURL ----

func TestToURL_Simple(t *testing.T) {
	a := Anchor{Style: "h", TextStart: "hello world"}
	u := ToURL(a)
	const want = "#:~:text=hello+world"
	if u != want {
		t.Errorf("want %q, got %q", want, u)
	}
}

func TestFromURL_RoundTrip(t *testing.T) {
	a := Anchor{
		Style:     "h",
		Prefix:    "before ",
		TextStart: "the match",
		Suffix:    " after",
	}
	u := ToURL(a)
	got, err := FromURL("h", u)
	if err != nil {
		t.Fatalf("FromURL: %v", err)
	}
	if got.Prefix != a.Prefix || got.TextStart != a.TextStart || got.Suffix != a.Suffix {
		t.Errorf("round-trip mismatch: want %+v, got %+v", a, got)
	}
}

func TestResolve_ChangedContext_Fails(t *testing.T) {
	// The text is still there, once, but its prefix is not.
	body := []byte("slow brown fox")
	a := Anchor{Style: "h", Prefix: "quick ", TextStart: "brown fox"}
	if Resolve(body, &a) {
		t.Errorf("resolved at %d,%d with its context gone", a.Q0, a.Q1)
	}
}
