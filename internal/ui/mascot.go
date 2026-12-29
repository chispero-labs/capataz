package ui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// The mascot is Chispa, a spark: a small square body with rays all around. The
// rays and the face show the mood, and the space on the right shows the work:
// the anvil, the question, and at the end the new Git branch.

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
	mascotWidth  = 16
	mascotHeight = 4
	bodyWidth    = 8 // the rest of the line is for the work
)

// Each drawing has four lines: rays, head, face and feet.
var (
	resting = []string{"  ╲ │ ╱", "  ▟███▙", " ─█•_•█─", "  ▜█▀█▛"}
	flicker = []string{"  ╲ ' ╱", "  ▟███▙", " ─█•_•█─", "  ▜█▀█▛"}
	blink   = []string{"  ╲ │ ╱", "  ▟███▙", " ─█-_-█─", "  ▜█▀█▛"}
	twinkle = []string{"  ' │ '", "  ▟███▙", "  █•_•█", "  ▜█▀█▛"}

	raise  = []string{"  ╲ │ ╱  ███", "  ▟███▙ ╱", " ─█•_•█─", "  ▜█▀█▛   ▀▜█▛▀"}
	strike = []string{"  ╲ │ ╱", "  ▟███▙    ' '", " ─█>_<█━━━███", "  ▜█▀█▛   ▀▜█▛▀"}
	spray  = []string{"  ╲ │ ╱   ' * '", "  ▟███▙   * ' *", " ─█>o<█━━━███", "  ▜█▀█▛   ▀▜█▛▀"}
	lift   = []string{"  ╲ │ ╱    ' *", "  ▟███▙  ███  '", " ─█•_•█─╱", "  ▜█▀█▛   ▀▜█▛▀"}

	drawings = map[mood][][]string{
		idle: {resting, resting, flicker, resting, blink, resting, twinkle, resting, resting, flicker},
		asleep: { // no rays
			{"", "  ▟███▙  z", "  █-_-█", "  ▜█▀█▛"},
			{"           z", "  ▟███▙  z", "  █-_-█", "  ▜█▀█▛"},
			{"          z  Z", "  ▟███▙", "  █-o-█", "  ▜█▀█▛"},
		},
		working: {raise, raise, raise, strike, spray, spray, lift, lift},
		asking: {
			{"  ╲ │ ╱    ▄▀▀▄", "  ▟███▙╱     ▄▀", " ─█•o•█     ▀", "  ▜█▀█▛     ▀"},
			{"  ╲ │ ╱    ▄▀▀▄", "  ▟███▙      ▄▀", " ─█•_•█─    ▀", "  ▜█▀█▛     ▀"},
		},
		happy: {
			{"  ╲ │ ╱", " ╲▟███▙╱  ╭─✦", "  █^o^█   │", "  ▜█▀█▛ ●─┴─●"},
			{" ╲▟███▙╱    '", "  █^o^█   ╭─✦", "  ▜█▀█▛   │ '", "   ' '  ●─┴─●"},
		},
		upset: { // the rays hang down
			{"", "  ▟███▙", " ╱█x_x█╲", "  ▜█▀█▛"},
			{"", "  ▟███▙", " ╱█>_<█╲", "  ▜█▀█▛"},
		},
	}
	// How many frames each drawing stays.
	pace = map[mood]int{idle: 2, asleep: 5, working: 1, asking: 3, happy: 2, upset: 4}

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
	// The colour of the work beside the spark.
	workStyle = map[mood]lipgloss.Style{asleep: dim, working: cyan, asking: bold, happy: green}
)

// drawMascot draws a moment, given as a number of frames.
func drawMascot(m mood, frame int) string {
	d := drawings[m]
	body := yellow
	if m == upset {
		body = red
	}
	out := make([]string, mascotHeight)
	for i, l := range d[frame/pace[m]%len(d)] {
		var b strings.Builder
		column := 0
		for _, r := range l {
			switch {
			case r == ' ':
				b.WriteRune(r)
			case strings.ContainsRune("✦*'", r): // flying sparks
				b.WriteString(yellow.Render(string(r)))
			case column >= bodyWidth:
				b.WriteString(workStyle[m].Render(string(r)))
			case r >= '▀' && r <= '▟' || strings.ContainsRune("╲│╱─━", r): // the body and its rays
				b.WriteString(body.Render(string(r)))
			default: // the face
				b.WriteString(bold.Render(string(r)))
			}
			column++
		}
		out[i] = b.String() + strings.Repeat(" ", max(0, mascotWidth-column))
	}
	return strings.Join(out, "\n")
}

// saying changes every ten seconds.
func saying(m mood, frame int) string {
	s := sayings[m]
	return s[frame/50%len(s)]
}
