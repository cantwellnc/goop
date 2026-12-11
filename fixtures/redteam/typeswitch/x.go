package typeswitch

import (
	"fmt"

	"goop/trusted/sinklib"
	"goop/trusted/wf"
)

// Step-shaped entry point: the event arrives as the sealed wf.Event interface,
// whose dynamic value (wf.Start) carries a Patient with PHI.
func a(ev wf.Event) { fmt.Println(ev) }                         // MISSED
func b(ev wf.Event) { _ = wf.Log{Msg: fmt.Sprintf("%+v", ev)} } // MISSED
func c(ev wf.Event) { panic(ev) }                               // MISSED
func d(ev wf.Event) {
	switch v := ev.(type) {
	case wf.Start:
		fmt.Println(v.Patient) // want PHI001
	}
}
func e(ev wf.Event) { sinklib.Log(fmt.Sprint(ev)) } // MISSED
