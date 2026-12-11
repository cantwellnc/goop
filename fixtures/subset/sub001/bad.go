// Fixture: SUB001 (package-level var, init).
package sub001

var counter int

func init() { counter = 1 }

func Get() int { return counter }
