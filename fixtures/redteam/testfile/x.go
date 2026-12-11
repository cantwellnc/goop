package testfile

import "goop/trusted/phi"

type P struct{ N phi.Sensitive[string] }

func Make() P { return P{} }
