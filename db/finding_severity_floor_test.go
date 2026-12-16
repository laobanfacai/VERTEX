package db

import "testing"

// TestSeverityFloor covers the ingest-side severity rubric backstop: confirmed
// high-impact classes the model graded "medium" are raised to "high", while
// low/unknown grades and non-high-impact classes are left untouched, and
// "critical" is never auto-assigned.
func TestSeverityFloor(t *testing.T) {
	cases := []struct {
		name  string
		class string
		sev   string
		want  string
	}{
		{"rce medium -> high", "Remote Code Execution", "medium", "high"},
		{"cmd-injection zh medium -> high", "命令注入", "medium", "high"},
		{"sqli dashed medium -> high", "sql-injection", "medium", "high"},
		{"authbypass zh medium -> high", "身份认证绕过", "medium", "high"},
		{"deser medium -> high", "Insecure Deserialization", "medium", "high"},
		{"webshell upload medium -> high", "Unrestricted File Upload", "medium", "high"},
		{"low stays low", "Remote Code Execution", "low", "low"},
		{"unknown stays unknown", "Remote Code Execution", "", ""},
		{"already high stays high", "SQL Injection", "high", "high"},
		{"critical never downgraded", "SQL Injection", "critical", "critical"},
		{"non-high-impact medium stays", "Verbose Error Message", "medium", "medium"},
		{"info-disclosure medium stays", "Information Disclosure", "medium", "medium"},
		{"no false positive on 'source'", "Source Map Exposure", "medium", "medium"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := severityFloor(RecordFindingInput{VulnClass: c.class, Severity: c.sev})
			if got != c.want {
				t.Fatalf("severityFloor(class=%q sev=%q) = %q, want %q", c.class, c.sev, got, c.want)
			}
		})
	}
}

// TestFindingFingerprintEndpointSplit verifies the looser-dedup behaviour:
// distinct exploitable endpoints under the same root cause now produce distinct
// fingerprints, while the same root+endpoint still collapses to one.
func TestFindingFingerprintEndpointSplit(t *testing.T) {
	base := RecordFindingInput{VulnClass: "IDOR", RootCauseKey: "missing-object-authz", HTTPMethod: "GET"}

	a := base
	a.Endpoint = "/api/orders/{id}"
	b := base
	b.Endpoint = "/api/invoices/{id}"
	aDup := base
	aDup.Endpoint = "/api/orders/{id}"

	fpA := findingFingerprint(a)
	fpB := findingFingerprint(b)
	fpADup := findingFingerprint(aDup)

	if fpA == "" || fpB == "" {
		t.Fatalf("expected non-empty fingerprints, got %q / %q", fpA, fpB)
	}
	if fpA == fpB {
		t.Fatalf("distinct endpoints under one root cause should not collapse: both %q", fpA)
	}
	if fpA != fpADup {
		t.Fatalf("same root+endpoint should dedup: %q != %q", fpA, fpADup)
	}

	// With no endpoint, pure root-cause findings still share one fingerprint.
	r1 := RecordFindingInput{VulnClass: "IDOR", RootCauseKey: "missing-object-authz"}
	r2 := RecordFindingInput{VulnClass: "IDOR", RootCauseKey: "missing-object-authz"}
	if f1, f2 := findingFingerprint(r1), findingFingerprint(r2); f1 == "" || f1 != f2 {
		t.Fatalf("endpoint-less root findings should dedup: %q vs %q", f1, f2)
	}
}
