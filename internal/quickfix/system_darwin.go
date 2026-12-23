package quickfix

import "github.com/tasantiago/patchd/internal/hoststate"

func newSystem() system { return macSystem{users: hoststate.LoggedUsers} }
