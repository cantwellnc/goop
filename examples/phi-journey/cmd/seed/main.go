// Command seed loads synthetic data into a FHIR server. With -advance it moves
// some journeys forward so that transitions can be watched.
//
// Every record here is invented. Never point this at a real system.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"
)

type object = map[string]any

func ref(r string) object { return object{"reference": r} }

var now = time.Now().UTC().Truncate(time.Hour)

func patient(id, family string) object {
	return object{"resourceType": "Patient", "id": id,
		"name": []object{{"family": family, "given": []string{"Synthetic"}}}, "birthDate": "1970-01-01"}
}

func appointment(id, status, patientID string, days int, basedOn ...string) object {
	start := now.AddDate(0, 0, days)
	a := object{"resourceType": "Appointment", "id": id, "status": status,
		"start": start.Format(time.RFC3339), "end": start.Add(30 * time.Minute).Format(time.RFC3339),
		"participant": []object{{"actor": ref("Patient/" + patientID), "status": "accepted"}}}
	for _, o := range basedOn {
		a["basedOn"] = []object{ref("ServiceRequest/" + o)}
	}
	return a
}

func encounter(id, status, patientID, appointmentID string) object {
	return object{"resourceType": "Encounter", "id": id, "status": status,
		"class":       object{"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "AMB"},
		"subject":     ref("Patient/" + patientID),
		"appointment": []object{ref("Appointment/" + appointmentID)}}
}

func order(id, code, patientID, encounterID string) object {
	return object{"resourceType": "ServiceRequest", "id": id, "status": "active", "intent": "order",
		"category": []object{{"coding": []object{{"system": "http://snomed.info/sct", "code": code}}}},
		"subject":  ref("Patient/" + patientID), "encounter": ref("Encounter/" + encounterID)}
}

func report(id, patientID, orderID string) object {
	return object{"resourceType": "DiagnosticReport", "id": id, "status": "final",
		"code": object{"text": "Synthetic panel"}, "subject": ref("Patient/" + patientID),
		"basedOn": []object{ref("ServiceRequest/" + orderID)}}
}

const (
	lab     = "108252007"
	imaging = "363679005"
	surgery = "387713003"
	consult = "11429006"
)

func initial() []object {
	return []object{
		patient("syn-p1", "Alder"), patient("syn-p2", "Birch"), patient("syn-p3", "Cedar"),
		patient("syn-p4", "Dogwood"), patient("syn-p5", "Elm"),

		// p1: upcoming visit.
		appointment("syn-a1", "booked", "syn-p1", 7),
		// p2: visit done, lab pending.
		appointment("syn-a2", "fulfilled", "syn-p2", -2),
		encounter("syn-e2", "finished", "syn-p2", "syn-a2"),
		order("syn-o2", lab, "syn-p2", "syn-e2"),
		// p3: imaging resulted, follow-up consult and procedure not booked.
		appointment("syn-a3", "fulfilled", "syn-p3", -10),
		encounter("syn-e3", "finished", "syn-p3", "syn-a3"),
		order("syn-o3a", imaging, "syn-p3", "syn-e3"),
		report("syn-r3", "syn-p3", "syn-o3a"),
		order("syn-o3b", consult, "syn-p3", "syn-e3"),
		order("syn-o3c", surgery, "syn-p3", "syn-e3"),
		// p4: missed the visit.
		appointment("syn-a4", "noshow", "syn-p4", -1),
		// p5: being seen now.
		appointment("syn-a5", "arrived", "syn-p5", 0),
		encounter("syn-e5", "in-progress", "syn-p5", "syn-a5"),
	}
}

func advanced() []object {
	return []object{
		appointment("syn-a1", "arrived", "syn-p1", 0),
		report("syn-r2", "syn-p2", "syn-o2"),
		appointment("syn-a3b", "booked", "syn-p3", 14, "syn-o3b"),
		appointment("syn-a3c", "booked", "syn-p3", 30, "syn-o3c"),
		encounter("syn-e5", "finished", "syn-p5", "syn-a5"),
		appointment("syn-a5", "fulfilled", "syn-p5", 0),
		order("syn-o5", consult, "syn-p5", "syn-e5"),
	}
}

func main() {
	base := flag.String("fhir", "http://localhost:8080/fhir", "FHIR base URL (loopback only)")
	advance := flag.Bool("advance", false, "move journeys to their next stage")
	flag.Parse()
	if err := seed(*base, *advance); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func seed(base string, advance bool) error {
	u, err := url.Parse(base)
	if err != nil {
		return err
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
	default:
		return fmt.Errorf("refusing to write test data to non-loopback host %q", u.Hostname())
	}

	resources := initial()
	if advance {
		resources = advanced()
	}
	entries := make([]object, len(resources))
	for i, r := range resources {
		path := fmt.Sprintf("%s/%s", r["resourceType"], r["id"])
		entries[i] = object{"resource": r, "request": object{"method": "PUT", "url": path}}
	}
	body, err := json.Marshal(object{"resourceType": "Bundle", "type": "transaction", "entry": entries})
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: time.Minute}
	res, err := client.Post(base, "application/fhir+json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		// The server's explanation (an OperationOutcome) can quote the
		// resources it refused, so only the status is reported.
		return fmt.Errorf("FHIR server answered status %d", res.StatusCode)
	}
	fmt.Printf("loaded %d synthetic resources\n", len(resources))
	return nil
}
