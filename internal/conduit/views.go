package conduit

import "fmt"

func views() []View { return nil }

// View draws the named view as a surface scene.
func (p *Plugin) View(name string) (*ViewResult, error) {
	return nil, fmt.Errorf("unknown view %q", name)
}
