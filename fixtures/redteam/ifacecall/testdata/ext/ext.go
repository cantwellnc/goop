// Package ext stands for code outside the checked module that names the module's PHI
// types. It is under testdata, so ./... does not check it.
package ext

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type Sender struct{}

func (Sender) Send(v phi.Sensitive[string]) { fmt.Printf("%#v\n", v) }

type Iface interface{ Send(v phi.Sensitive[string]) }

func Print(v phi.Sensitive[string]) { fmt.Println(v) }

var Hook func(v phi.Sensitive[string]) = Print

func Make() func(phi.Sensitive[string]) { return Print }
