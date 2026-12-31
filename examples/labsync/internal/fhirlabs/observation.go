package fhirlabs

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/cantwellnc/goop/trusted/phi"
)

// Observation is one laboratory result. Plain fields are identifiers and codes
// that nothing patient-specific can be written into (restricted charset or a
// fixed list). The result value is sealed; so is the subject reference, so that
// application code can pseudonymize it for logs (phi.Pseudonym takes a
// Sensitive) while using PatientID, which is plain, as the database key.
type Observation struct {
	ID        string // logical id, restricted charset
	VersionID string // meta.versionId, restricted charset; may be empty
	Status    string // registered, preliminary, final, amended, corrected, cancelled, entered-in-error
	LOINC     string // e.g. 2823-3 (potassium), digits and '-'
	Unit      string // UCUM unit, restricted charset
	Issued    string // instant, RFC 3339

	PatientID string                // from subject.reference "Patient/<id>"
	Subject   phi.Sensitive[string] // the same id, sealed, for phi.Pseudonym
	Value     phi.Sensitive[string] // valueQuantity.value as decimal text

	// Band is the result's classification against the caller's reference ranges,
	// computed here because the value is sealed and application code cannot read it.
	Band Band
}

// Band classifies a numeric result. It is a fixed list, so it carries no text.
type Band string

const (
	BandUnknown      Band = "unknown"
	BandNormal       Band = "normal"
	BandLow          Band = "low"
	BandHigh         Band = "high"
	BandCriticalLow  Band = "critical-low"
	BandCriticalHigh Band = "critical-high"
)

// Range is a reference range for one LOINC code.
type Range struct {
	CriticalLow, Low, High, CriticalHigh float64
}

// Ranges maps LOINC codes to reference ranges.
type Ranges map[string]Range

func (r Range) classify(v float64) Band {
	switch {
	case v <= r.CriticalLow:
		return BandCriticalLow
	case v < r.Low:
		return BandLow
	case v >= r.CriticalHigh:
		return BandCriticalHigh
	case v > r.High:
		return BandHigh
	}
	return BandNormal
}

// wire types: plain strings, never leave this package.
type wireBundle struct {
	ResourceType string `json:"resourceType"`
	Link         []struct {
		Relation string `json:"relation"`
		URL      string `json:"url"`
	} `json:"link"`
	Entry []struct {
		Resource json.RawMessage `json:"resource"`
	} `json:"entry"`
}

type wireObservation struct {
	ResourceType string `json:"resourceType"`
	ID           string `json:"id"`
	Meta         struct {
		VersionID string `json:"versionId"`
	} `json:"meta"`
	Status string `json:"status"`
	Code   struct {
		Coding []struct {
			System string `json:"system"`
			Code   string `json:"code"`
		} `json:"coding"`
	} `json:"code"`
	Subject struct {
		Reference string `json:"reference"`
	} `json:"subject"`
	Issued        string `json:"issued"`
	ValueQuantity *struct {
		Value json.Number `json:"value"`
		Unit  string      `json:"unit"`
		Code  string      `json:"code"`
	} `json:"valueQuantity"`
}

const loincSystem = "http://loinc.org"

var statuses = map[string]bool{
	"registered": true, "preliminary": true, "final": true, "amended": true,
	"corrected": true, "cancelled": true, "entered-in-error": true,
}

func idChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.'
}

func restricted(s string, max int, ok func(rune) bool) bool {
	if s == "" || len(s) > max {
		return false
	}
	for _, r := range s {
		if !ok(r) {
			return false
		}
	}
	return true
}

func unitChar(r rune) bool { return idChar(r) || strings.ContainsRune("/%*[]{}^_", r) }

// decodeBundle decodes a searchset bundle of Observations.
func (c *Client) decodeBundle(body []byte) ([]Observation, string, error) {
	var b wireBundle
	if json.Unmarshal(body, &b) != nil { // json's text can quote the input
		return nil, "", decodeErr("bundle", -1)
	}
	if b.ResourceType != "Bundle" {
		return nil, "", decodeErr("resourceType", -1)
	}
	var next string
	for _, l := range b.Link {
		if l.Relation == "next" {
			next = l.URL
		}
	}
	out := make([]Observation, 0, len(b.Entry))
	for i, e := range b.Entry {
		o, field := c.decodeObservation(e.Resource)
		if field != "" {
			return nil, "", decodeErr(field, i)
		}
		out = append(out, o)
	}
	return out, next, nil
}

// decodeObservation returns the observation, or the name of the first field that
// failed (a constant from this function, never input text).
func (c *Client) decodeObservation(raw json.RawMessage) (Observation, string) {
	var w wireObservation
	if json.Unmarshal(raw, &w) != nil {
		return Observation{}, "resource"
	}
	if w.ResourceType != "Observation" {
		return Observation{}, "resourceType"
	}
	if !restricted(w.ID, 64, idChar) {
		return Observation{}, "id"
	}
	if w.Meta.VersionID != "" && !restricted(w.Meta.VersionID, 64, idChar) {
		return Observation{}, "meta.versionId"
	}
	if !statuses[w.Status] {
		return Observation{}, "status"
	}
	pid, ok := strings.CutPrefix(w.Subject.Reference, "Patient/")
	if !ok || !restricted(pid, 64, idChar) {
		return Observation{}, "subject.reference"
	}
	var loinc string
	for _, cd := range w.Code.Coding {
		if cd.System == loincSystem && restricted(cd.Code, 16, func(r rune) bool { return r >= '0' && r <= '9' || r == '-' }) {
			loinc = cd.Code
			break
		}
	}
	o := Observation{
		ID:        w.ID,
		VersionID: w.Meta.VersionID,
		Status:    w.Status,
		LOINC:     loinc,
		Issued:    w.Issued,
		PatientID: pid,
		Subject:   phi.New(pid, "[withheld]", c.grant().Policy()),
		Band:      BandUnknown,
	}
	if w.ValueQuantity != nil {
		v, err := strconv.ParseFloat(string(w.ValueQuantity.Value), 64)
		if err != nil { // strconv's text quotes the value
			return Observation{}, "valueQuantity.value"
		}
		if w.ValueQuantity.Unit != "" && !restricted(w.ValueQuantity.Unit, 32, unitChar) {
			return Observation{}, "valueQuantity.unit"
		}
		o.Unit = w.ValueQuantity.Unit
		o.Value = phi.New(string(w.ValueQuantity.Value), "[withheld]", c.grant().Policy())
		if r, ok := c.Ranges[loinc]; ok {
			o.Band = r.classify(v)
		}
	}
	return o, ""
}

// DefaultRanges are adult reference ranges for a few common tests (illustrative).
var DefaultRanges = Ranges{
	"2823-3":  {CriticalLow: 2.5, Low: 3.5, High: 5.1, CriticalHigh: 6.0}, // potassium, mmol/L
	"2951-2":  {CriticalLow: 120, Low: 135, High: 145, CriticalHigh: 160}, // sodium, mmol/L
	"2345-7":  {CriticalLow: 2.5, Low: 3.9, High: 7.8, CriticalHigh: 25},  // glucose, mmol/L
	"38483-4": {CriticalLow: 0, Low: 50, High: 110, CriticalHigh: 500},    // creatinine, umol/L
}
