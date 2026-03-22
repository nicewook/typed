//go:build !windows

package overlay

type noopController struct{}

func NewController() (Controller, error) {
	return &noopController{}, nil
}

func (c *noopController) Show() {}

func (c *noopController) Hide() {}

func (c *noopController) SetLevel(level float64) {}

func (c *noopController) Close() error { return nil }
