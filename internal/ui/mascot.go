package ui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// The mascot is Chispa, a spark who rides on the shoulders of a giant and tells
// him where to go. The giant is the worker, so he only opens his eyes when the
// work is done. The spark's flame shows how it is going.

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
	mascotHeight = 6
)

// Each drawing has six lines: three for the spark and three for the giant.
var (
	resting = []string{"     ,", "    ▟█▙", "   (• •)", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"}
	flicker = []string{"      '", "    ▟█▙", "   (• •)", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"}
	blink   = []string{"     ,", "    ▟█▙", "   (- -)", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"}
	look    = []string{"    ,", "    ▟█▙", "   ( ••)", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"}
	hum     = []string{"      '", "    ▟█▙", "   (• •)", " ▄███████▄ ♪", " █  ─ ─  █", " █   o   █"}

	drawings = map[mood][][]string{
		idle: {resting, flicker, blink, resting, look, hum},
		asleep: {
			{"", "     ▖", "   (- -) z", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"},
			{"", "     ▗    z", "   (- -) z", " ▄███████▄", " █  ─ ─  █ z", " █   o   █"},
			{"        z", "     ▖  z", "   (-o-)", " ▄███████▄ z", " █  ─ ─  █", " █   O   █"},
		},
		working: {
			{"    ' ,", "    ▟█▙     ▄█▄", "   (•o•)╯    │", " ▄███████▄  ╱", " █  ─ ─  █ ╱", " █   ▄   █"},
			{"     , '", "    ▟█▙", "   (•o•)━   ▄█▄", " ▄███████▄  ╱", " █  ─ ─  █ ╱", " █   ▄   █"},
			{"   ' ▲ ,", "    ▟█▙", "   (>o<)", " ▄███████▄", " █  ─ ─  █   ▐▌ *", " █   o   █━━━▐▌"},
			{"   , ▲ '", "    ▟█▙ '", "  ╰(•o•)      '", " ▄███████▄   ' *", " █  ─ ─  █   ▐▌", " █   ▄   █━━━▐▌ '"},
		},
		asking: {
			{"     ,", "    ▟█▙  ?", "   (•o•)╯", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"},
			{"      '", "    ▟█▙   ?", "   (• •)╯", " ▄███████▄ ?", " █  ─ ─  █", " █   ▂   █"},
		},
		happy: {
			{"   ' ▲ '", "    ▟█▙", "  ╲(^o^)╱", " ▄███████▄ ✦", " █  • •  █", " █  ╰─╯  █"},
			{"  ✦  ▲  ✦", "  ╲ ▟█▙ ╱", "   (^o^)   ✦", " ▄███████▄", " █  ^ ^  █", " █  ╰─╯  █"},
		},
		upset: {
			{"      ~", "     ~", "   (x_x)", " ▄███████▄", " █  ─ ─  █", " █  ╭─╮  █"},
			{"     ~", "      ~", "   (>_<)", " ▄███████▄", " █  ─ ─  █ '", " █  ╭─╮  █"},
		},
	}
	// How many frames each drawing stays.
	pace = map[mood]int{idle: 5, asleep: 5, working: 1, asking: 3, happy: 2, upset: 4}

	sayings = map[mood][]string{
		idle: {"Where to, boss?", "He's strong. I'm the bright one.", "All I need is a task to light up.",
			"Point at something and we'll build it.", "Small, but I start fires."},
		asleep: {"Zzz… just embers…"},
		working: {"Left! No, MY left", "Hot, hot, hot", "Careful with that production server", "Mind the semicolon",
			"Straight on until the tests pass", "Hit it again", "Not that file. The other one", "Now we're cooking", "Almost there",
			"Sparks are normal. Probably"},
		asking: {"Whoa, stop! Boss, a question."},
		happy:  {"We did it! (He helped.)", "Open your eyes, big guy. Look!", "Lit!"},
		upset:  {"Pfff…", "I said LEFT.", "Got a match, boss?"},
	}
)

// drawMascot draws a moment, given as a number of frames.
func drawMascot(m mood, frame int) string {
	d := drawings[m]
	lines := d[frame/pace[m]%len(d)]
	spark := yellow
	if m == upset {
		spark = dim // gone out
	}
	out := make([]string, mascotHeight)
	for i, l := range lines {
		l += strings.Repeat(" ", max(0, mascotWidth-lipgloss.Width(l)))
		if i < 3 {
			l = spark.Render(l)
		} else {
			l = cyan.Render(l)
		}
		out[i] = l
	}
	return strings.Join(out, "\n")
}

// saying changes every ten seconds.
func saying(m mood, frame int) string {
	s := sayings[m]
	return s[frame/50%len(s)]
}
