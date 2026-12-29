package ui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// The mascot is Cedalion, the small guide who sat on the shoulders of a blind
// giant and told him where to go. The giant is the worker, so he only opens his
// eyes when the work is done.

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
	mascotHeight = 5
)

// Each drawing has five lines: two for Cedalion and three for the giant.
var (
	resting = []string{"    ▗█▖", "   (• •)", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"}
	blink   = []string{"    ▗█▖", "   (- -)", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"}
	look    = []string{"    ▗█▖", "   ( ••)", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"}
	hum     = []string{"    ▗█▖", "   (• •)", " ▄███████▄ ♪", " █  ─ ─  █", " █   o   █"}

	drawings = map[mood][][]string{
		idle: {resting, blink, resting, look, hum, resting},
		asleep: {
			{"    ▗█▖", "   (- -) z", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"},
			{"    ▗█▖   z", "   (- -) z", " ▄███████▄", " █  ─ ─  █ z", " █   o   █"},
			{"    ▗█▖ z z", "   (-o-)", " ▄███████▄ z", " █  ─ ─  █", " █   O   █"},
		},
		working: {
			{"    ▗█▖     ▄█▄", "   (•o•)╯    │", " ▄███████▄  ╱", " █  ─ ─  █ ╱", " █   ▄   █"},
			{"    ▗█▖", "   (•o•)━   ▄█▄", " ▄███████▄  ╱", " █  ─ ─  █ ╱", " █   ▄   █"},
			{"    ▗█▖", "   (>o<)", " ▄███████▄", " █  ─ ─  █   ▐▌ *", " █   o   █━━━▐▌"},
			{"    ▗█▖", "  ╰(•o•)      '", " ▄███████▄   ' *", " █  ─ ─  █   ▐▌", " █   ▄   █━━━▐▌ '"},
		},
		asking: {
			{"    ▗█▖  ?", "   (•o•)╯", " ▄███████▄", " █  ─ ─  █", " █   ▂   █"},
			{"    ▗█▖   ?", "   (• •)╯", " ▄███████▄ ?", " █  ─ ─  █", " █   ▂   █"},
		},
		happy: {
			{"    ▗█▖", "  ╲(^o^)╱", " ▄███████▄ ✦", " █  • •  █", " █  ╰─╯  █"},
			{"  ╲ ▗█▖ ╱", "   (^o^)   ✦", " ▄███████▄", " █  ^ ^  █", " █  ╰─╯  █"},
		},
		upset: {
			{"    ▗█▖", "   (x_x)", " ▄███████▄ '", " █  ─ ─  █", " █  ╭─╮  █"},
			{"    ▗█▖ '", "   (>_<)", " ▄███████▄", " █  ─ ─  █ '", " █  ╭─╮  █"},
		},
	}
	// How many frames each drawing stays.
	pace = map[mood]int{idle: 5, asleep: 5, working: 1, asking: 3, happy: 2, upset: 4}

	sayings = map[mood][]string{
		idle: {"Where to, boss?", "He's strong. I'm the one with the ideas.", "Nice view from up here.",
			"Point at something and we'll build it.", "He can't see, but he never complains."},
		asleep: {"Zzz… five more minutes…"},
		working: {"Left! No, MY left", "A bit higher", "Careful with that production server", "Mind the semicolon",
			"Straight on until the tests pass", "Hit it again", "Not that file. The other one", "Duck", "Almost there",
			"Trust me, I can see it from here"},
		asking: {"Whoa, stop! Boss, a question."},
		happy:  {"We did it! (He helped.)", "Open your eyes, big guy. Look!", "Exactly where I pointed."},
		upset:  {"I said LEFT.", "That wall was there before… wasn't it?"},
	}
)

// drawMascot draws a moment, given as a number of frames.
func drawMascot(m mood, frame int) string {
	d := drawings[m]
	lines := d[frame/pace[m]%len(d)]
	guide := yellow
	if m == upset {
		guide = red
	}
	out := make([]string, mascotHeight)
	for i, l := range lines {
		l += strings.Repeat(" ", max(0, mascotWidth-lipgloss.Width(l)))
		if i < 2 {
			l = guide.Render(l)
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
