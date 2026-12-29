package ui

import (
	_ "embed"
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// The mascot is the Chispero, a tiny blacksmith whose hair is a flame: it blazes
// when he works, and it is small and blue when something fails. He is drawn in
// pixels: each character on the screen shows two, one above the other.

const frameTime = 200 * time.Millisecond

type mood int

const (
	idle mood = iota
	asleep
	working
	asking
	happy
	upset
)

const (
	mascotWidth  = 18
	mascotHeight = 6 // lines, of two pixels each
)

// mascot.txt has the drawings of each mood after a line with its name. Each
// letter is a pixel of that colour, and a dot is empty.
//
//go:embed mascot.txt
var mascotArt string

var (
	drawings = readDrawings(mascotArt)

	pixels = map[byte]string{
		'r': "#e5383b",
		'o': "#ff8c1a",
		'y': "#ffd23f",
		'w': "#fff1b8",
		's': "#f4b58f",
		'e': "#2b2036",
		'a': "#4169a8",
		'm': "#9aa5b8",
		'd': "#5f6b8c",
		'b': "#a0522d",
		'c': "#2f7bff",
		'l': "#7cc4ff",
	}

	// How many frames each drawing stays.
	pace = map[mood]int{idle: 2, asleep: 4, working: 1, asking: 2, happy: 2, upset: 2}

	sayings = map[mood][]string{
		idle: {"Got an idea? I'll light it.", "Small, but I start things.", "One task. One spark. Stand back.",
			"I run on tasks and bad puns.", "Point me at something."},
		asleep: {"Zzz… just embers…"},
		working: {"Hot, hot, hot", "Mind the semicolon", "Hit it again", "Not that file. The other one",
			"Now we're cooking", "Forging ahead", "Sparks are normal. Probably", "Tests first, applause later",
			"It's only a bug until I hit it", "Almost there"},
		asking: {"Quick question, boss.", "Your call. I'll keep warm."},
		happy:  {"Lit! It's on its own branch.", "Fresh from the forge.", "Bright idea, boss."},
		upset:  {"Pfff…", "Well, that fizzled.", "Got a match, boss?"},
	}
)

func readDrawings(art string) map[mood][][]string {
	names := map[string]mood{"idle": idle, "asleep": asleep, "working": working, "asking": asking, "happy": happy, "upset": upset}
	all := map[mood][][]string{}
	for _, part := range strings.Split(art, "= ")[1:] {
		name, frames, _ := strings.Cut(part, "\n")
		for _, f := range strings.Split(strings.TrimSpace(frames), "\n\n") {
			all[names[name]] = append(all[names[name]], strings.Split(f, "\n"))
		}
	}
	return all
}

// drawMascot draws a moment, given as a number of frames.
func drawMascot(m mood, frame int) string {
	d := drawings[m]
	rows := d[frame/pace[m]%len(d)]
	if m == idle {
		rows = d[waiting(frame)]
	}
	out := make([]string, mascotHeight)
	for i := range out {
		var b strings.Builder
		for x := range mascotWidth {
			b.WriteString(twoPixels(rows[2*i][x], rows[2*i+1][x]))
		}
		out[i] = b.String()
	}
	return strings.Join(out, "\n")
}

// waiting chooses a drawing of the idle mood. The first two have open eyes, the
// third has them closed, and in the last two he looks away. The flame always
// moves, and the eyes rarely.
func waiting(frame int) int {
	flame := frame / pace[idle] % 2
	switch t := frame % 60; {
	case t == 14 || t == 42:
		return 2
	case t >= 26 && t < 32:
		return 4 + flame
	}
	return flame
}

func twoPixels(top, bottom byte) string {
	style := lipgloss.NewStyle()
	switch {
	case top == '.' && bottom == '.':
		return " "
	case top == '.':
		return style.Foreground(lipgloss.Color(pixels[bottom])).Render("▄")
	case bottom == '.':
		return style.Foreground(lipgloss.Color(pixels[top])).Render("▀")
	}
	return style.Foreground(lipgloss.Color(pixels[top])).Background(lipgloss.Color(pixels[bottom])).Render("▀")
}

// The demo shows every mood once, for a number of frames. Waiting starts just
// before a blink.
var demo = []struct {
	mood
	name          string
	start, frames int
}{
	{idle, "waiting", 12, 20},
	{working, "working", 0, 18},
	{asking, "asking", 0, 18},
	{happy, "finished", 0, 24},
	{upset, "failed", 0, 24},
	{asleep, "asleep", 0, 24},
}

// demoAt returns the mood, its frame and a title for a moment of the demo.
func demoAt(frame int) (m mood, at int, title string, ok bool) {
	for i, d := range demo {
		if frame < d.frames {
			return d.mood, d.start + frame, fmt.Sprintf("demo %d/%d: %s", i+1, len(demo), d.name), true
		}
		frame -= d.frames
	}
	return 0, 0, "", false
}

// saying changes every ten seconds.
func saying(m mood, frame int) string {
	s := sayings[m]
	return s[frame/50%len(s)]
}
