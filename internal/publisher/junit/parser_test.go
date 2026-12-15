package junit

import (
	"reflect"
	"strings"
	"testing"
)

const suite = `<?xml version="1.0" encoding="UTF-8"?><testsuites><testsuite name="outer"><testsuite name="inner" tests="99999999999999999999">
<properties><property name="ignore" value="secret"/></properties>
<testcase classname="cart" name="buy" time="0.0015"><properties><property name="qali.caseId" value="11111111-1111-4111-8111-111111111111"/></properties><flakyFailure time="0.2">secret</flakyFailure><system-out>secret</system-out><system-err>secret</system-err></testcase>
<testcase name="other"><skipped/></testcase><testcase name="other"><error/></testcase>
<testcase name="third"><failure/><rerunError/></testcase></testsuite></testsuite></testsuites>`

func TestJUnit(t *testing.T) {
	rows, err := Parse(strings.NewReader(suite))
	if err != nil || len(rows) != 6 {
		t.Fatal(len(rows), err)
	}
	for i, status := range []string{"failed", "passed", "skipped", "error", "failed", "error"} {
		if rows[i].Status != status {
			t.Fatal(i, rows[i])
		}
	}
	if rows[0].Name != "cart.buy" || rows[1].CaseID == nil || *rows[1].CaseID != *rows[0].CaseID || rows[0].DurationMs != 200 || rows[1].DurationMs != 2 || rows[2].Name != "outer.inner.other" {
		t.Fatal(rows)
	}
	again, err := Parse(strings.NewReader(suite))
	if err != nil || !reflect.DeepEqual(rows, again) {
		t.Fatal("nondeterministic mapping")
	}
}

func TestRejectJUnit(t *testing.T) {
	for i, bad := range []string{"", "<other/>", "<testsuite/>", "<testsuite><testcase></testsuite>", `<!DOCTYPE testsuite [<!ENTITY x "x">]><testsuite><testcase name="&x;"/></testsuite>`, `<?xml version="1.0" encoding="UTF-16"?><testsuite><testcase name="one"/></testsuite>`,
		`<testsuite><testcase name="one"><properties><property name="qali.caseId" value="11111111-1111-4111-8111-111111111111"/><property name="qali.caseId" value="11111111-1111-4111-8111-111111111111"/></properties></testcase></testsuite>`,
		`<testsuite><testcase name="x" name="x"/></testsuite>`, `<testsuite><testcase name="x" time="NaN"/></testsuite>`, `<testsuite><testcase name="x"><properties><property name="qali.caseId" value="invalid"/></properties></testcase></testsuite>`,
		strings.Repeat("<testsuite>", 65) + `<testcase name="x"/>` + strings.Repeat("</testsuite>", 65),
		"<testsuite>" + strings.Repeat(`<testcase name="x"/>`, 10001) + "</testsuite>",
		`<testsuite><testcase name="x"/><system-out>` + strings.Repeat("a", MaxBytes) + `</system-out></testsuite>`,
		suite + suite, suite + "garbage"} {
		if rows, err := Parse(strings.NewReader(bad)); err == nil || len(rows) > 0 {
			t.Fatalf("accepted invalid report %d", i)
		}
	}
}

func FuzzJUnit(f *testing.F) {
	f.Add(suite)
	f.Add("<testsuite/>")
	f.Add(`<!DOCTYPE testsuite [<!ENTITY x "a">]><testsuite><testcase name="&x;"/></testsuite>`)
	f.Add(`<?xml version="1.0" encoding="UTF-16"?><testsuite><testcase name="x"/></testsuite>`)
	f.Add(`<testsuite><testcase name="one"/></testsuite>`)
	f.Fuzz(func(t *testing.T, s string) {
		rows, err := Parse(strings.NewReader(s))
		if err != nil && len(rows) != 0 || len(rows) > 10000 {
			t.Fatal("partial or excessive results")
		}
		if err == nil {
			again, secondErr := Parse(strings.NewReader(s))
			if secondErr != nil || !reflect.DeepEqual(rows, again) {
				t.Fatal("unstable mapping")
			}
			for _, row := range rows {
				if _, _, ok := row.Normalize(); !ok {
					t.Fatal("mapped result outside the ingestion contract")
				}
			}
		}
	})
}
