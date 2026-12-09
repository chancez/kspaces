package spaces

// stepArgs are steps as the words of kitty's actions.
func stepArgs(steps []step) [][]string {
	var out [][]string
	for _, s := range steps {
		out = append(out, s.args())
	}
	return out
}

// stepArgsOf is stepArgs of what returned steps, and its error.
func stepArgsOf(steps []step, err error) ([][]string, error) {
	return stepArgs(steps), err
}
