//go:build !windows

package chatwin

import "context"

// Window: a janela só existe no Windows.
type Window struct{}

func Start(context.Context, Host) (*Window, error) { return nil, ErrUnsupported }

func (*Window) Show(View) bool        { return false }
func (*Window) Reveal() bool          { return false }
func (*Window) Done() <-chan struct{} { return nil }
