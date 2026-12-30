//go:build bubbles

package keys

func init() {
	g := &Groups[len(Groups)-1]
	g.Actions = append(g.Actions,
		Info{NextBubble, "Enlarge the next speech bubble", reading, "z"},
		Info{PreviousBubble, "Enlarge the previous one", reading, "Z"})
}
