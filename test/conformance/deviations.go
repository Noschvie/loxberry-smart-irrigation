// SPDX-License-Identifier: MIT

package conformance

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Deviation is a known, wanted difference between a backend and the target
// behaviour of the API specification. Tests assert the target behaviour;
// where a backend deviates, the test asserts the documented actual behaviour
// of that backend instead and the deviation shows up in the summary. A
// deviation is never adapted silently: removing an entry makes the
// affected tests expect the target behaviour.
type Deviation struct {
	ID       string
	Issue    string   // BE item or decision, e.g. "BE-02 (#2)"
	Summary  string   // actual behaviour of the deviating backends
	Target   string   // behaviour of the API specification / Go backend
	Backends []string // backends that show the actual behaviour
}

// deviations lists every expected deviation. IDs: BE-nn-... for the backend
// issues, E-nn-... for decisions, DOC-nn for differences between
// openapi.yaml and the Node reference that are still to be aligned.
var deviations = []Deviation{
	{
		ID: "BE-02-LOXONE-FAIL", Issue: "BE-02 (#2), E-03",
		Summary:  "Loxone answers HTTP 500: the start still returns 200 success:true and the zone is stored as active",
		Target:   "HTTP 502 with success:false and error; the zone stays inactive",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-02-NO-TARGET", Issue: "BE-02 (#2), BE-03 (#3)",
		Summary:  "Tasmota zone without topic: nothing is switched, the start returns 200 success:true",
		Target:   "HTTP 502 with success:false and error",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-02-UNCONFIRMED", Issue: "BE-02 (#2), E-03",
		Summary:  "Tasmota without feedback: success:true without any hint that the device did not confirm",
		Target:   "success:true with confirmed:false",
		Backends: []string{BackendNode},
	},
	{
		ID: "NEW-01-TASMOTA-SUBSCRIBE", Issue: "new finding, no BE item yet",
		Summary:  "Tasmota feedback topics are subscribed only for devices known at MQTT connect; a device added later gets no feedback until the MQTT connection restarts",
		Target:   "feedback of a new Tasmota device is processed immediately",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-03-CREATE", Issue: "BE-03 (#3)",
		Summary:  "POST /zones ignores control_method and stores every new zone as tasmota without topic",
		Target:   "control_method and target of the request are stored together",
		Backends: []string{BackendNode},
	},
	{
		ID: "E-05-NO-METHOD", Issue: "E-05, BE-03 (#3)",
		Summary:  "POST /zones without control_method creates a zone (200)",
		Target:   "HTTP 400; the old GUI can no longer create zones",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-03-INVALID", Issue: "BE-03 (#3), E-05",
		Summary:  "POST /zones without name answers HTTP 500 with the SQLite error text",
		Target:   "HTTP 400 with error",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-08-PARTIAL", Issue: "BE-08 (#8)",
		Summary:  "POST /seasonal-factors/bulk with an invalid value keeps the months before it changed",
		Target:   "HTTP 400 and no month changed",
		Backends: []string{BackendNode},
	},
	{
		ID: "DOC-01", Issue: "openapi.yaml vs. Node (decision pending)",
		Summary:  "openapi.yaml documents POST /zones/stop-all, Node serves POST /zones/stopall (404 for stop-all)",
		Target:   "openapi.yaml and the backend use the same path",
		Backends: []string{BackendNode},
	},
	{
		ID: "DOC-02", Issue: "openapi.yaml vs. Node (decision pending)",
		Summary:  "openapi.yaml documents POST /sequences/{id}/run, Node serves POST /sequences/{id}/start (404 for run)",
		Target:   "openapi.yaml and the backend use the same path",
		Backends: []string{BackendNode},
	},
	{
		ID: "DOC-03", Issue: "openapi.yaml vs. Node, E-10 (decision pending)",
		Summary:  "GET /history/stats is documented but not served (404)",
		Target:   "served as documented",
		Backends: []string{BackendNode},
	},
	{
		ID: "DOC-04", Issue: "openapi.yaml vs. Node, E-10 (decision pending)",
		Summary:  "GET /tasmota/devices is documented but not served (404)",
		Target:   "served as documented",
		Backends: []string{BackendNode},
	},
}

var (
	deviationMu   sync.Mutex
	deviationHits = map[string][]string{} // ID -> tests
)

func lookupDeviation(id string) Deviation {
	for _, d := range deviations {
		if d.ID == id {
			return d
		}
	}
	panic(fmt.Sprintf("unknown deviation %q", id))
}

// Deviates reports whether the backend under test shows deviation id. If so,
// the test is marked, the deviation logged and the responses rs (if any)
// are flagged in the records for the OpenAPI check.
func (e *Env) Deviates(t *testing.T, id string, rs ...*Response) bool {
	t.Helper()
	d := lookupDeviation(id)
	if !slices.Contains(d.Backends, e.Backend) {
		return false
	}
	t.Logf("EXPECTED DEVIATION %s [%s]: %s (target: %s)", d.ID, d.Issue, d.Summary, d.Target)
	for _, r := range rs {
		if r != nil && r.rec != nil {
			r.rec.Deviations = append(r.rec.Deviations, id)
		}
	}
	deviationMu.Lock()
	if !slices.Contains(deviationHits[id], t.Name()) {
		deviationHits[id] = append(deviationHits[id], t.Name())
	}
	deviationMu.Unlock()
	return true
}

// deviationSummary lists the deviations seen in this run and those of the
// backend that no test exercised.
func deviationSummary(backend string) string {
	deviationMu.Lock()
	defer deviationMu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "Expected deviations of backend %q:\n", backend)
	ids := make([]string, 0, len(deviations))
	for _, d := range deviations {
		if slices.Contains(d.Backends, backend) {
			ids = append(ids, d.ID)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		b.WriteString("  none\n")
	}
	for _, id := range ids {
		d := lookupDeviation(id)
		tests := deviationHits[id]
		state := "seen in " + strings.Join(tests, ", ")
		if len(tests) == 0 {
			state = "NOT EXERCISED"
		}
		fmt.Fprintf(&b, "  %-18s %-28s %s\n  %18s %s\n", id, d.Issue, d.Summary, "", state)
	}
	return b.String()
}
