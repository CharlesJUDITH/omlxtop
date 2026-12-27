package ui

// Theme holds the colors. In every theme, cool is what goes into the model and
// warm is what comes out, so the two directions read the same everywhere.
type Theme struct {
	Name              string
	In1, In2          RGB // prompt, dim to bright
	Out1, Out2        RGB // answer, dim to bright
	Models            []RGB
	Good, Warn, Bad   RGB
	Text, Soft, Faint RGB
	Line, Track, Back RGB
}

type ink struct{ text, soft, faint, line, track, back string }

var (
	onDark  = ink{"#ECE8E1", "#A39E95", "#6E6A63", "#3A3733", "#2A2825", "#121110"}
	onLight = ink{"#23201C", "#645F57", "#8E887E", "#D3CDC2", "#E4DFD5", "#FBF9F5"}
)

type tint struct {
	name                   string
	in1, in2, out1, out2   string
	models                 []string
	good, warn, bad        string
	lIn1, lIn2, lOut1, lO2 string // for light terminals
}

var tints = []tint{
	{"ember", "#2F6F9F", "#7CC8FF", "#E2572B", "#FFC46B",
		[]string{"#F08A4B", "#5FB3A8", "#C9A24B", "#8E9BD8", "#D47A9A"},
		"#8CC29A", "#E9B949", "#F2654A", "#2C6F9E", "#0F5C94", "#B8430F", "#D4691A"},
	{"reef", "#5B5FC7", "#A9B4FF", "#0E9C8A", "#8CF2C9",
		[]string{"#35C4A7", "#8F9BFF", "#E0B45A", "#E58A7B", "#6FB7E9"},
		"#7FD6A4", "#E6C25A", "#F0708A", "#4A4FB5", "#383C9C", "#0B7468", "#0C8A6E"},
	{"signal", "#7D8A2E", "#D7F25C", "#C23A78", "#FF9ECB",
		[]string{"#E8609F", "#B8D344", "#5EC1D6", "#F2A65A", "#A693E6"},
		"#A5D66B", "#F0C048", "#FF6257", "#5F6B12", "#4A5508", "#A3205C", "#C43A79"},
	{"paper", "#7A766F", "#D8D3C9", "#A8A298", "#FFFFFF",
		[]string{"#C9C4BA", "#8F8A81", "#E6E2DA", "#6F6B64", "#ADA89F"},
		"#CFCAC0", "#E9B949", "#F2654A", "#7A766F", "#4B4741", "#5A564F", "#1B1916"},
}

// ThemeNames lists the themes.
func ThemeNames() []string {
	var out []string
	for _, t := range tints {
		out = append(out, t.name)
	}
	return out
}

// ThemeIndex finds a theme by name, or gives -1.
func ThemeIndex(name string) int {
	for i, t := range tints {
		if t.name == name {
			return i
		}
	}
	return -1
}

func theme(i int, dark bool) Theme {
	t := tints[((i%len(tints))+len(tints))%len(tints)]
	k := onDark
	if !dark {
		k = onLight
		t.in1, t.in2, t.out1, t.out2 = t.lIn1, t.lIn2, t.lOut1, t.lO2
	}
	th := Theme{Name: t.name, In1: hex(t.in1), In2: hex(t.in2), Out1: hex(t.out1), Out2: hex(t.out2),
		Good: hex(t.good), Warn: hex(t.warn), Bad: hex(t.bad), Text: hex(k.text), Soft: hex(k.soft),
		Faint: hex(k.faint), Line: hex(k.line), Track: hex(k.track), Back: hex(k.back)}
	for _, m := range t.models {
		c := hex(m)
		if !dark {
			c = mix(c, th.Text, 0.3)
		}
		th.Models = append(th.Models, c)
	}
	if !dark {
		th.Good, th.Warn, th.Bad = mix(th.Good, th.Text, 0.5), mix(th.Warn, th.Text, 0.4), mix(th.Bad, th.Text, 0.2)
	}
	return th
}
