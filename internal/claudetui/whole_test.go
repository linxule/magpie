package claudetui

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// TestWholeIn: the words Claude Code records of a pasted message are taken
// as whole whatever it trims, wraps, numbers or takes out, and a message
// that lost a block of its words is not (#5205, which lost 1 KB blocks),
// nor one that lost an image.
func TestWholeIn(t *testing.T) {
	long := strings.Repeat("line of words 中文 ", 400)
	cases := []struct {
		name   string
		sent   string
		said   []string
		whole  bool
		images int        // sent
		rows   []heardRow // said, with its images
	}{
		{"as sent", "hello there", []string{"hello there"}, true, 0, nil},
		{"trimmed and wrapped", "\n/command and more\n", []string{"/command and more"}, true, 0, nil},
		{"a long paste's tags", long, []string{"\n<pasted_content id=\"a1\">\n" + long + "\n</pasted_content id=\"a1\">\n"}, true, 0, nil},
		{"image marks", "look at this\n\n", []string{"[Image #1] look at this"}, true, 0, nil},
		{"a zero-width space taken out", "a\u200bb", []string{"ab"}, true, 0, nil},
		{"tabs as spaces", "a\tb", []string{"a    b"}, true, 0, nil},
		{"the user's mark", userMark + "go on", []string{"[user message]\ngo on"}, true, 0, nil},
		{"a later row is its", "the message", []string{"another row", "the message"}, true, 0, nil},
		{"no row read", "the message", nil, true, 0, nil},
		{"a block lost", long, []string{long[:1024] + long[2048:]}, false, 0, nil},
		{"its end lost", long, []string{long[:len(long)/2]}, false, 0, nil},
		{"taken as many pastes", long, []string{"<pasted_content id=\"a1\">\n" + long[:990] + "\n</pasted_content id=\"a1\">\n<pasted_content id=\"a2\">\n" + long[990:] + "\n</pasted_content id=\"a2\">"}, false, 0, nil},
		{"other words", "the message", []string{"another row"}, false, 0, nil},
		{"its images", "look\n", nil, true, 2, []heardRow{{"[Image #1] [Image #2] look", 2}}},
		{"an image lost", "look\n", nil, false, 2, []heardRow{{"[Image #1] look", 1}}},
		{"an image alone", "", nil, true, 1, []heardRow{{"[Image #1]", 1}}},
		{"a queued row says no images", "look\n", nil, true, 1, []heardRow{{"look", -1}}},
		{"images, but a word lost", "look here\n", nil, false, 1, []heardRow{{"look", 1}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows := c.rows
			for _, w := range c.said {
				rows = append(rows, heardRow{w, 0})
			}
			err := wholeIn(c.sent, c.images, rows, nil)
			if (err == nil) != c.whole {
				t.Fatalf("wholeIn = %v, want whole %v", err, c.whole)
			}
			var cut *messageCut
			if err != nil && !errors.As(err, &cut) {
				t.Fatalf("wholeIn = %#v, want a messageCut", err)
			}
		})
	}
}

// BenchmarkWholeIn: a 256 KB message checked against its record, a long
// paste's, read in place.
func BenchmarkWholeIn(b *testing.B) {
	sent := strings.Repeat("line of words 中文 and more\n", 256<<10/30)
	said := []heardRow{{"\n<pasted_content id=\"a1\">\n" + sent + "</pasted_content id=\"a1\">\n", 0}}
	b.SetBytes(int64(len(sent)))
	b.ReportAllocs()
	for b.Loop() {
		if wholeIn(sent, 0, said, nil) != nil {
			b.Fatal("not whole")
		}
	}
}

// TestWordsSkipRange: words reads U+3001 to U+FDFF (except U+3164) as
// letters without asking unicode, as none of them is white space, a
// control or an invisible character.
func TestWordsSkipRange(t *testing.T) {
	for r := rune(0x3001); r < 0xfe00; r++ {
		if r == 0x3164 {
			continue
		}
		if unicode.IsSpace(r) || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			t.Fatalf("%U is white space, a control or an invisible character", r)
		}
	}
}

// TestHold: what Claude Code answers while its message is checked is let
// out after the check when the message was whole, and never when it
// wasn't, the check's error alone told.
func TestHold(t *testing.T) {
	var b strings.Builder
	s := &shim{out: &b, sid: "s1"}
	s.hold()
	s.emit(map[string]any{"type": "stream_event"})
	if b.Len() > 0 {
		t.Fatal("an answer got out while its message was checked")
	}
	if s.unhold(nil) != nil || !strings.Contains(b.String(), "stream_event") {
		t.Fatalf("a whole message's answer wasn't let out: %q", b.String())
	}
	s.emit(map[string]any{"type": "assistant"})
	if !strings.Contains(b.String(), "assistant") {
		t.Fatal("held after the check")
	}
	b.Reset()
	s.hold()
	s.emit(map[string]any{"type": "stream_event"})
	err := s.unhold(&messageCut{got: 1, sent: 2})
	s.emit(map[string]any{"type": "result", "subtype": "success"})
	s.tell(map[string]any{"type": "result", "is_error": true, "result": Unpastable + err.Error()})
	if strings.Contains(b.String(), "stream_event") || strings.Contains(b.String(), "success") ||
		!strings.Contains(b.String(), Unpastable) {
		t.Fatalf("a cut message's answer got out: %q", b.String())
	}
}

// TestWholeInTaken: the image files' paths Claude Code says it took as
// images are left out of the words pasted, where it recorded the message
// without them, and their images out of the count; any other words lost
// still fail it (planner2's screenshots, a worker's summary of them,
// 2.1.319).
func TestWholeInTaken(t *testing.T) {
	a, b := `C:\s\a.png`, `C:\s\b.png`
	long := strings.Repeat("line of words 中文\n", 400)
	cases := []struct {
		name   string
		sent   string
		images int
		row    heardRow
		taken  []string
		whole  bool
	}{
		{"lines taken", "fix this\n" + a + "\nand this\n" + b + "\n", 0,
			heardRow{"[Image #1] [Image #2]\n\n<pasted_content id=\"x\">\nfix this\nand this\n</pasted_content id=\"x\">\n", 2}, []string{a, b}, true},
		{"two on a line", a + " " + b + "\nlook", 0, heardRow{"[Image #1] [Image #2]look", 2}, []string{a, b}, true},
		{"quoted, with a space", `"C:\s b\a.png"` + "\nlook", 0, heardRow{"[Image #1]look", 1}, []string{`C:\s b\a.png`}, true},
		{"one left as words", a + "\n" + `C:\s\missing.png` + "\nmore", 0, heardRow{"[Image #1]" + `C:\s\missing.png` + "\nmore", 1}, []string{a}, true},
		{"more on its line stays", a + "|\n" + a + "\n", 0, heardRow{"[Image #1]" + a + "|", 1}, []string{a}, true},
		{"the same path left in words before", "see " + a + " here\n" + a + "\n", 0, heardRow{"[Image #1]see " + a + " here", 1}, []string{a}, true},
		{"beside an image pasted", "look\n" + a, 1, heardRow{"[Image #1] [Image #2]look", 2}, []string{a}, true},
		{"one pasted as an image, its path not in the words", "look", 1, heardRow{"[Image #1] look", 1}, []string{`C:\tmp\paste.png`}, true},
		{"a long one with paths, whole", long + a + "\n" + long, 0, heardRow{"[Image #1]" + long + long, 1}, []string{a}, true},
		{"paths taken, a word lost", a + "\nlook here\n", 0, heardRow{"[Image #1]look", 1}, []string{a}, false},
		{"a long one with paths, a block lost", long + a + "\n" + long, 0, heardRow{"[Image #1]" + long[:1024] + long[2048:] + long, 1}, []string{a}, false},
		{"a path taken, an image pasted lost", "look\n" + a, 1, heardRow{"[Image #1]look", 1}, []string{a}, false},
		{"a path at the start and the end", a + "\nlook\n" + b, 0, heardRow{"[Image #1] [Image #2]look", 2}, []string{a, b}, true},
		{"one path taken twice", a + "\nlook\n" + a + "\n", 0, heardRow{"[Image #1] [Image #2]look", 2}, []string{a, a}, true},
		{"one path twice, taken once", a + "\nlook\n" + a + "\n", 0, heardRow{"[Image #1]look\n" + a, 1}, []string{a}, true},
		{"after a CJK word", "看图\n" + a + "\n中文", 0, heardRow{"[Image #1]看图\n中文", 1}, []string{a}, true},
		{"cut in the middle of a path", "look\n" + a + "\nmore", 0, heardRow{"[Image #1]look\nC:\\s", 1}, []string{a}, false},
		{"a word lost between paths", a + "\nlook\n" + b + "\nmore", 0, heardRow{"[Image #1] [Image #2]look", 2}, []string{a, b}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := wholeIn(c.sent, c.images, []heardRow{c.row}, c.taken)
			if (err == nil) != c.whole {
				t.Fatalf("wholeIn = %v, want whole %v", err, c.whole)
			}
			var cut *messageCut
			if err != nil && !errors.As(err, &cut) {
				t.Fatalf("wholeIn = %#v, want a messageCut", err)
			}
		})
	}
}

// TestWholeInUnexplained: a row with more images than were pasted, for
// which Claude Code hasn't said it took as many of the paste's paths
// (not yet, not at all, or a path made its own, as in WSL), is not judged
// rather than failed each time; a cut is still one where it has said.
func TestWholeInUnexplained(t *testing.T) {
	a := `C:\s\a.png`
	for _, c := range []struct {
		name  string
		sent  string
		row   heardRow
		taken []string
	}{
		{"not yet said", a + "\nlook", heardRow{"[Image #1]look", 1}, nil},
		{"said otherwise", a + "\nlook", heardRow{"[Image #1]look", 1}, []string{"/mnt/c/s/a.png"}},
		{"fewer said than taken", a + "\n" + `C:\s\b.png` + "\nlook", heardRow{"[Image #1] [Image #2]look", 2}, []string{a}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := wholeIn(c.sent, 0, []heardRow{c.row}, c.taken); !errors.Is(err, errUnexplained) {
				t.Fatalf("wholeIn = %v, want errUnexplained", err)
			}
		})
	}
	// a later row of the message, whole, is still taken
	if err := wholeIn("look", 0, []heardRow{{"[Image #1]", 1}, {"look", 0}}, nil); err != nil {
		t.Fatalf("wholeIn = %v, want whole", err)
	}
}

// TestHeardTaken: the paths Claude Code says it took are kept only while a
// message is checked, have it checked again, and end with it.
func TestHeardTaken(t *testing.T) {
	row := json.RawMessage(`{"role":"user","content":[{"type":"text","text":"[Image: source: C:\\s\\a.png]"}]}`)
	s := &shim{rowsCh: make(chan struct{}, 1)}
	s.heardTaken(row)
	if s.taken != nil || len(s.rowsCh) > 0 {
		t.Fatal("kept with no message checked")
	}
	s.said = []heardRow{}
	s.heardTaken(row)
	if !slices.Equal(s.taken, []string{`C:\s\a.png`}) || len(s.rowsCh) != 1 {
		t.Fatalf("taken %q, %d signals", s.taken, len(s.rowsCh))
	}
	s.heardAll()
	if s.said != nil || s.taken != nil {
		t.Fatal("kept after the message")
	}
}

// TestImageSources: the meta row Claude Code records after a message for
// the paths it took as images (2.1.319), and rows that aren't it.
func TestImageSources(t *testing.T) {
	row := `{"role":"user","content":[{"type":"text","text":"[Image: source: C:\\s\\red.png]"},{"type":"text","text":"[Image: source: C:\\s b\\blue.png]"}]}`
	if got := imageSources(json.RawMessage(row)); !slices.Equal(got, []string{`C:\s\red.png`, `C:\s b\blue.png`}) {
		t.Fatalf("imageSources = %q", got)
	}
	for _, r := range []string{`{"role":"user","content":"[Image: source: C:\\x.png]"}`, `{"role":"user","content":[{"type":"text","text":"caveat"}]}`} {
		if got := imageSources(json.RawMessage(r)); got != nil {
			t.Fatalf("imageSources(%s) = %q", r, got)
		}
	}
}

// The recorded spellings here come from Claude Code 2.1.334's offline
// paste expansion. The surrounding paste tags are Claude Code's own.
func TestWholeInNeutralizedPaste(t *testing.T) {
	const open = "<pasted_content id=\"a123\">\n"
	const close = "\n</pasted_content id=\"a123\">"
	const literal = "<pasted_content id=\"doc\">\nexample\n</pasted_content id=\"doc\">"
	for _, tc := range []struct {
		name, sent, got string
		ok              bool
	}{
		{"bare", "中文 <pasted_content> 😀", `中文 <\pasted_content> 😀`, true},
		{"closing", "</pasted_content>", `<\/pasted_content>`, true},
		{"nested ids", `<pasted_content id="ab"><pasted_content>x</pasted_content></pasted_content id="ab">`, `<\pasted_content id="ab"><\pasted_content>x<\/pasted_content><\/pasted_content id="ab">`, true},
		{"literal pair inside wrapper", literal, literal, true},
		{"literal pair with wrapper id", open + "example" + close, open + "example" + close, true},
		{"changed inner id", literal, strings.ReplaceAll(literal, "doc", "other"), false},
		{"lost inner tags", literal, "example", false},
		{"lost inner text", literal, strings.ReplaceAll(literal, "example", ""), false},
		{"mixed", `typed <pasted_content> and <pasted_content id="abc">`, `typed <pasted_content> and <\pasted_content id="abc">`, true},
		{"already escaped", `<\pasted_content> <pasted_content>`, `<\pasted_content> <\pasted_content>`, true},
		{"extra slash", `<\pasted_content>`, `<\\pasted_content>`, false},
		{"slash removed", `<\pasted_content>`, `<pasted_content>`, false},
		{"uppercase", "<PASTED_CONTENT>", `<\PASTED_CONTENT>`, true},
		{"hyphen", "<pasted-content>", `<\pasted-content>`, true},
		{"spaced close", "< /pasted_content>", `<\ /pasted_content>`, true},
		{"punctuation", "<pasted_content.foo>", `<\pasted_content.foo>`, true},
		{"wide", "＜ｐａｓｔｅｄ＿ｃｏｎｔｅｎｔ＞", `<\ｐａｓｔｅｄ＿ｃｏｎｔｅｎｔ＞`, true},
		{"format inside name", "〈p\u200basted–content>", "<\\p\u200basted–content>", true},
		{"hangul filler inside name", "<p\u3164asted_content>", `<\pasted_content>`, true},
		{"cgj inside name", "<p\u034fasted_content>", `<\pasted_content>`, true},
		{"variation selector inside name", "<p\ufe0fasted_content>", `<\pasted_content>`, true},
		{"khitan filler inside name", "<p\U00016fe4asted_content>", `<\pasted_content>`, true},
		{"composable NFD a-acute inside name", "<pa\u0301sted_content>", "<\\p\u00e1sted_content>", true},
		{"composable NFD p-acute inside name", "<p\u0301asted_content>", "<\\\u1e55asted_content>", true},
		{"precomposed NFC a-acute inside name", "<p\u00e1sted_content>", "<\\p\u00e1sted_content>", true},
		{"composable NFD trailing t-diaeresis", "<pasted_content\u0308>", "<\\pasted_conten\u1e97>", true},
		{"longer hyphenated name after trailing mark", "<pasted_content\u0308-x>", "<\\pasted_conten\u1e97-x>", false},
		{"nonbreaking space", "<pasted_content\u00a0id=x>", "<\\pasted_content\u00a0id=x>", true},
		{"colon", "<pasted_content:abc>", `<\pasted_content:abc>`, true},
		{"deleted literal", `before <pasted_content id="a"> after`, "before after", false},
		{"changed literal id", `<pasted_content id="a">`, `<pasted_content id="b">`, false},
		{"spurious marker", "hello", `hello </pasted_content id="b">`, false},
		{"ordinary angle quote", "《pasted_content>", `<\pasted_content>`, false},
		{"longer hyphenated name", "<pasted_content-x>", `<\pasted_content-x>`, false},
		{"space inside name", "<p asted_content>", `<\p asted_content>`, false},
		{"different id", `<pasted_content id="ab">`, `<\pasted_content id="ac">`, false},
		{"missing word", `a <pasted_content> b`, `a <\pasted_content>`, false},
		{"different word", `a <pasted_content> b`, `a <\pasted_content> c`, false},
		{"unrelated slash", `a\b <pasted_content>`, `ab <\pasted_content>`, false},
		{"other tag", `<pasted_contentx>`, `<\pasted_contentx>`, false},
		{"changed Unicode suffix", `<pasted_content文>`, `<\pasted_content字>`, false},
		{"partial name", `<pasted_conten`, `<\pasted_conten`, false},
		{"truncated tag", `<pasted_content>`, `<\pasted_content`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := wholeIn(tc.sent, 0, []heardRow{{open + tc.got + close, 0}}, nil)
			if (err == nil) != tc.ok {
				t.Fatalf("wholeIn = %v, want accepted %v", err, tc.ok)
			}
		})
	}
	const sent = "look at /tmp/image.png <pasted_content>"
	row := heardRow{open + `look at <\pasted_content>` + close, 2}
	if err := wholeIn(sent, 1, []heardRow{row}, []string{"/tmp/image.png"}); err != nil {
		t.Fatal(err)
	}
	row.images--
	if err := wholeIn(sent, 1, []heardRow{row}, []string{"/tmp/image.png"}); err == nil {
		t.Fatal("accepted a missing image")
	}
}

// TestWholeInCutPasteCount: a paste Claude Code wrapped and recorded cut
// is told as the characters it lost, its wrapper's tags not counted as the
// message's: they were left out of the count before the wrapper was read
// by its pairs, and the error's "N of M characters" says what was lost.
func TestWholeInCutPasteCount(t *testing.T) {
	long := strings.Repeat("line of words 中文 ", 400)
	row := "\n\n<pasted_content id=\"a1b2\">\n" + long[:len(long)-20] + "\n</pasted_content id=\"a1b2\">\n"
	err := wholeIn(long, 0, []heardRow{{row, 0}}, nil)
	var cut *messageCut
	if !errors.As(err, &cut) {
		t.Fatalf("wholeIn = %v, want a messageCut", err)
	}
	if cut.got >= cut.sent || cut.got != letters(long[:len(long)-20], nil) {
		t.Fatalf("got %d of %d characters, want the paste's own %d", cut.got, cut.sent, letters(long[:len(long)-20], nil))
	}
}

// TestWholeInEscapedWrapper: a caller that is Claude Code itself sends a
// paste it was given, wrapper and all, and Claude Code 2.1.334 escapes
// that wrapper's tags as its own paste's text, typed or pasted (#8631).
// The rows are what 2.1.334's own neutralizer and wrapper make of it, run
// on the sent bytes; a word lost inside is still a cut message.
func TestWholeInEscapedWrapper(t *testing.T) {
	const sent = "look at this:\n<pasted_content id=\"a1b2\">\nhello there\n</pasted_content id=\"a1b2\">\nand answer"
	const typed = "look at this:\n<\\pasted_content id=\"a1b2\">\nhello there\n<\\/pasted_content id=\"a1b2\">\nand answer"
	pasted := "\n\n<pasted_content id=\"c3d4\">\n" + typed + "\n</pasted_content id=\"c3d4\">\n"
	for _, c := range []struct {
		name, row string
		whole     bool
	}{
		{"typed", typed, true},
		{"pasted", pasted, true},
		{"typed, a word lost", strings.Replace(typed, "there", "", 1), false},
		{"pasted, a word lost", strings.Replace(pasted, "there", "", 1), false},
		{"pasted, its end lost", pasted[:strings.Index(pasted, "and answer")] + "\n</pasted_content id=\"c3d4\">\n", false},
		{"pasted, the inner id changed", strings.Replace(pasted, "a1b2", "a1b3", 1), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := wholeIn(sent, 0, []heardRow{{c.row, 0}}, nil); (err == nil) != c.whole {
				t.Fatalf("wholeIn = %v, want whole %v", err, c.whole)
			}
		})
	}
}

// TestWholeInInvisibleChars: Claude Code 2.1.340's prompt sanitizer strips
// invisible and non-whitespace control characters (default-ignorable code
// points, variation selectors outside emoji/keycaps, format characters,
// non-whitespace controls, U+1107F and U+16FE4) while keeping visible ones
// (such as U+2800 Braille blank and U+FFFD). Stripped invisible characters
// never fail a whole message as Unpastable, while real truncation and lost
// visible characters still do.
func TestWholeInInvisibleChars(t *testing.T) {
	// Production failure shape: 198,616 non-space characters with one
	// invisible character stripped leaves 198,615 recorded characters.
	// Old words.next() counted U+3164 and U+FE0F inside its (0x3000, 0xfeff)
	// CJK fast path and failed with "recorded 198615 of the message's 198616
	// characters".
	pad := strings.Repeat("a", 198614)
	for _, tc := range []struct {
		name string
		r    rune
	}{
		{"hangul filler in 198616-char prompt", 0x3164},
		{"variation selector in 198616-char prompt", 0xfe0f},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := pad + string(tc.r) + "z"
			said := pad + "z"
			if err := wholeIn(sent, 0, []heardRow{{said, 0}}, nil); err != nil {
				t.Fatalf("wholeIn = %v, want whole", err)
			}
		})
	}

	cases := []struct {
		name  string
		sent  string
		said  string
		whole bool
	}{
		// Inside the old (0x3000, 0xfeff) CJK fast path:
		{"hangul filler U+3164", "中文\u3164hello", "中文hello", true},
		{"variation selector 1 U+FE00", "a\ufe00b", "ab", true},
		{"variation selector 15 U+FE0E stripped", "a\ufe0eb", "ab", true},
		{"variation selector 16 U+FE0F stripped", "✓\ufe0f done", "✓ done", true},
		{"emoji variation selector U+FE0F kept", "heart \u2764\ufe0f keycap 1\ufe0f\u20e3", "heart \u2764\ufe0f keycap 1\ufe0f\u20e3", true},

		// Other_Default_Ignorable_Code_Point & Variation_Selector:
		{"combining grapheme joiner U+034F", "a\u034fb", "ab", true},
		{"hangul choseong/jungseong fillers", "a\u115f\u1160b", "ab", true},
		{"khmer inherent vowels U+17B4..U+17B5", "a\u17b4\u17b5b", "ab", true},
		{"mongolian FVS and MVS U+180B..U+180F", "a\u180b\u180e\u180fb", "ab", true},
		{"unassigned DI U+2065", "a\u2065b", "ab", true},
		{"halfwidth hangul filler U+FFA0", "a\uffa0b", "ab", true},
		{"unassigned DI U+FFF0..U+FFF8", "a\ufff0\ufff8b", "ab", true},
		{"interlinear annotations U+FFF9..U+FFFB", "a\ufff9\ufffa\ufffbb", "ab", true},
		{"brahmi number joiner U+1107F", "a\U0001107fb", "ab", true},
		{"egyptian hieroglyph format U+13430", "a\U00013430b", "ab", true},
		{"khitan small script filler U+16FE4", "a\U00016fe4b", "ab", true},
		{"shorthand and musical format controls", "a\U0001bca0\U0001d173b", "ab", true},
		{"plane 14 tags and variation selectors supplement", "a\U000e0000\U000e0001\U000e0041\U000e0100\U000e01ef\U000e0200b", "ab", true},

		// Controls: non-whitespace Cc stripped; whitespace controls normalized to newline:
		{"C0 controls stripped", "a\x00\x01\x08\x1fb", "ab", true},
		{"DEL and C1 controls stripped", "a\x7f\u0080\u009fb", "ab", true},
		{"VT, FF and NEL normalized to newline", "a\x0bb\x0cc\u0085d", "a\nb\nc\nd", true},

		// Leading, trailing, and space-adjacent invisible characters:
		{"leading and trailing invisible", "\u3164hello\ufe0f", "hello", true},
		{"invisible between spaces", "a \u3164 b", "a  b", true},
		{"invisible next to space", "a\u3164 b", "a b", true},

		// Real truncation and visible characters Claude Code keeps MUST fail:
		{"braille pattern blank U+2800 lost", "a\u2800b", "ab", false},
		{"replacement char U+FFFD lost", "a\ufffdb", "ab", false},
		{"invalid UTF-8 byte lost", "a\xffb", "ab", false},
		{"object replacement char U+FFFC lost", "a\ufffcb", "ab", false},
		{"musical null notehead U+1D159 lost", "a\U0001d159b", "ab", false},
		{"egyptian blank U+13441 lost", "a\U00013441b", "ab", false},
		{"combining acute U+0301 lost", "e\u0301", "e", false},
		{"uncomposed combining acute U+0301 lost", "b\u0301", "b", false},
		{"neighbors of U+3164 and U+FE00 lost", "\u3163\u3165\ufdff", "\u3163\ufdff", false},
		{"word lost alongside stripped invisible", "hello\u3164 world", "hello", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := wholeIn(c.sent, 0, []heardRow{{c.said, 0}}, nil)
			if (err == nil) != c.whole {
				t.Fatalf("wholeIn = %v, want whole %v", err, c.whole)
			}
			var cut *messageCut
			if err != nil && !errors.As(err, &cut) {
				t.Fatalf("wholeIn = %#v, want a messageCut", err)
			}
		})
	}
}

// TestWholeInNFCAndLiveIncident: Claude Code 2.1.340 normalizes input to
// Unicode NFC on paste/type intake before its submit sanitizer removes
// invisible characters. In the live 63-message app.log incident ("Claude Code
// recorded 198615 of the message's 198616 characters" beside "Removed 1
// invisible character from your prompt"), one code block carried a BOM
// fixture ("fs.writeFileSync(file, '\ufeff# Title\\r\\n...')", triggering the
// status-bar banner) while a prose-diff test in the same conversation carried
// decomposed NFD "Cafe\u0301" ("diffProse('Caf\u00e9 culture', 'Cafe\u0301
// culture')"), which NFC collapsed from 5 runes to 4 ("Caf\u00e9").
func TestWholeInNFCAndLiveIncident(t *testing.T) {
	const (
		bomSent = "fs.writeFileSync(file, '\ufeff# Title\\r\\n\\r\\n## One\\r\\n');"
		bomSaid = "fs.writeFileSync(file, '# Title\\r\\n\\r\\n## One\\r\\n');"
		nfdSent = "assert.equal(hasProseChanges(diffProse('Caf\u00e9 culture', 'Cafe\u0301 culture')), false);"
		nfdSaid = "assert.equal(hasProseChanges(diffProse('Caf\u00e9 culture', 'Caf\u00e9 culture')), false);"
	)
	sentHead := bomSent + "\n" + nfdSent + "\n"
	saidHead := bomSaid + "\n" + nfdSaid + "\n"
	// Pad to the exact 198,615 NFC non-space letter count from the live turn
	// (198,616 un-normalized non-space runes before Cafe\u0301 -> Caf\u00e9).
	pad := strings.Repeat("a", 198615-letters(saidHead, nil))
	liveSent := sentHead + pad
	liveSaid := "\n<pasted_content id=\"a1b2\">\n" + saidHead + pad + "\n</pasted_content id=\"a1b2\">\n"
	if err := wholeIn(liveSent, 0, []heardRow{{liveSaid, 0}}, nil); err != nil {
		t.Fatalf("live BOM + NFD Cafe\\u0301 replay failed: %v", err)
	}

	cases := []struct {
		name  string
		sent  string
		said  string
		whole bool
	}{
		{"NFD Cafe\\u0301 composed to NFC Caf\\u00e9", "Cafe\u0301 culture", "Caf\u00e9 culture", true},
		{"NFD at index 0 composed to NFC", "e\u0301clair", "\u00e9clair", true},
		{"singleton U+2126 OHM SIGN to U+03A9", "10 \u2126", "10 \u03a9", true},
		{"Hangul Jamo composed to syllable", "\u1100\u1161\u11a8", "\uac01", true},
		{"canonical combining mark reordering", "a\u0301\u0323 and a\u0323\u0301", "\u1ea1\u0301 and \u1ea1\u0301", true},
		{"non-composable combining mark kept", "a b\u0301", "a b\u0301", true},
		// Stage order in Claude Code 2.1.340: NFC runs at paste intake before
		// invisible stripping at submit, so an invisible char between base and
		// combining mark blocks NFC composition and leaves base + mark.
		{"invisible between base and mark blocks NFC (U+200B)", "e\u200b\u0301", "e\u0301", true},
		{"invisible between base and mark blocks NFC (U+3164)", "e\u3164\u0301", "e\u0301", true},
		{"mixed NFD and invisible-blocked mark", "Cafe\u0301 and e\u200b\u0301", "Caf\u00e9 and e\u0301", true},
		{"mixed NFD and neutralized paste tag", "Cafe\u0301 <p\u3164asted_content> <pa\u0301sted_content>", "Caf\u00e9 <\\pasted_content> <\\p\u00e1sted_content>", true},
		// Verbatim stand-in fallback (mock transcripts that do not run NFC):
		{"verbatim NFD stand-in still accepted", "Cafe\u0301 culture", "Cafe\u0301 culture", true},
		// Strict NFC, not NFKC: compatibility ligature U+FB01 is not expanded
		// to "fi" by Claude Code 2.1.340, and real word loss still fails.
		{"compatibility ligature U+FB01 replaced by fi rejected", "\ufb01le", "file", false},
		{"accent lost after NFD rejected", "Cafe\u0301 culture", "Cafe culture", false},
		{"word lost alongside NFD rejected", "Cafe\u0301 culture", "Caf\u00e9", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := wholeIn(c.sent, 0, []heardRow{{c.said, 0}}, nil)
			if (err == nil) != c.whole {
				t.Fatalf("wholeIn = %v, want whole %v", err, c.whole)
			}
			var cut *messageCut
			if err != nil && !errors.As(err, &cut) {
				t.Fatalf("wholeIn = %#v, want a messageCut", err)
			}
		})
	}

	// macOS APFS/HFS+ NFD image paths taken by Claude Code match whether
	// sent or [Image: source: ...] is NFC or NFD.
	const nfdPath = "/tmp/Cafe\u0301.png"
	const nfcPath = "/tmp/Caf\u00e9.png"
	for _, tc := range []struct {
		name, sent string
		taken      []string
		images     int
		row        string
	}{
		{"NFD sent, NFC taken", "look\n" + nfdPath + "\nhere", []string{nfcPath}, 1, "[Image #1]look\nhere"},
		{"NFC sent, NFD taken", "look\n" + nfcPath + "\nhere", []string{nfdPath}, 1, "[Image #1]look\nhere"},
		{"NFD sent, NFD taken", "look\n" + nfdPath + "\nhere", []string{nfdPath}, 1, "[Image #1]look\nhere"},
		{"quoted NFD path with space, NFC taken", "look\n\"/tmp/Cafe\u0301 1.png\"\nhere", []string{"/tmp/Caf\u00e9 1.png"}, 1, "[Image #1]look\nhere"},
		{"mixed NFC and NFD paths in one message", "look\n" + nfcPath + "\nand\n/tmp/Re\u0301sume\u0301.png\nhere", []string{nfdPath, "/tmp/R\u00e9sum\u00e9.png"}, 2, "[Image #1] [Image #2]look\nand\nhere"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := wholeIn(tc.sent, 0, []heardRow{{tc.row, tc.images}}, tc.taken); err != nil {
				t.Fatalf("wholeIn = %v, want whole", err)
			}
		})
	}
}

// TestWordsInvisibleAllRunes: every Unicode code point is classified
// consistently by words.next() and pasteName(): spaces produce a space,
// invisible and non-whitespace control characters (Claude Code 2.1.340's
// prompt sanitizer set) are skipped as nothing and accepted inside
// pasteName, and every other valid rune is kept as itself.
func TestWordsInvisibleAllRunes(t *testing.T) {
	re := pasteName()
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		isSpace := unicode.IsSpace(r)
		isInv := !isSpace && (unicode.In(r, unicode.Cc, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) || r == 0x1107f || r == 0x16fe4)
		s := string(r)
		w := words{s: "a" + s + "b"}
		r1, r2, r3 := w.next(), w.next(), w.next()
		switch {
		case isSpace:
			if r1 != 'a' || r2 != ' ' || r3 != 'b' || w.next() != -1 {
				t.Fatalf("space %U read as %U %U %U", r, r1, r2, r3)
			}
		case isInv:
			if r1 != 'a' || r2 != 'b' || r3 != -1 {
				t.Fatalf("invisible %U read as %U %U %U, want skipped", r, r1, r2, r3)
			}
			if !re.MatchString("p" + s + "asted_content>") {
				t.Fatalf("pasteName did not match invisible %U inside pasted_content", r)
			}
		default:
			if r1 != 'a' || r2 != r || r3 != 'b' || w.next() != -1 {
				t.Fatalf("visible %U read as %U %U %U, want kept", r, r1, r2, r3)
			}
		}
	}
	for _, r := range []rune{' ', '\t', '\n', '\u00a0', '\u2800', '\ufffd', 'x'} {
		if re.MatchString("p" + string(r) + "asted_content>") {
			t.Fatalf("pasteName matched visible/space %U inside pasted_content", r)
		}
	}
}
