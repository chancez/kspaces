package spaces

import (
	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// step is a step of opening a session: switching to it, session and the file it would be saved in, or
// launching a pane.
type step struct {
	session, goTo string
	launch        *term.Launch
}

// goToStep switches to session, see gotoSession.
func goToStep(cfg config.Config, session string) step {
	return step{session: session, goTo: SessionFile(cfg, session)}
}

func launchStep(l term.Launch) step { return step{launch: &l} }
func (s step) isLaunch() bool       { return s.launch != nil }

// args is the step as the words of a kitty action, as the log and tests have it.
func (s step) args() []string {
	if s.launch != nil {
		return kitty.LaunchArgs(*s.launch)
	}
	return []string{"goto_session", s.goTo}
}

// do does the step.
func (s step) do() error {
	if s.launch != nil {
		_, err := term.Current().Launch(*s.launch)
		return err
	}
	return term.Current().Switch(s.session, s.goTo)
}

// doSteps does each of steps in turn, stopping at one that fails.
func doSteps(steps []step) error {
	for _, s := range steps {
		if err := s.do(); err != nil {
			return err
		}
	}
	return nil
}

// inSessionOf is l in session, see placeVars: its place's variables before its own, and its space's ID
// before the rest of its environment.
func inSessionOf(l term.Launch, session string) term.Launch {
	l.Session = session
	l.Vars = append(placeVars(session), l.Vars...)
	l.Env = append(placeEnv(session), l.Env...)
	return l
}

// placeEnv is the environment of a pane opened in session: its space's ID, see placeVars.
func placeEnv(session string) []string {
	if id := SpaceIDOf(session); id != "" {
		return []string{"KSPACES_SPACE_ID=" + id}
	}
	return nil
}
