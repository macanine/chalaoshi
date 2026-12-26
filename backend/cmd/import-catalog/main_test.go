package main

import (
	"reflect"
	"testing"
)

func TestParseDisplayCode(t *testing.T) {
	cases := []struct {
		kcdm, xskcdm          string
		wantCode, wantOldCode string
		wantDisplay           string
	}{
		{"CS1017F", "CS1017F（211B0010）", "CS1017F", "211B0010", "CS1017F（211B0010）"},
		{"MARX1003G", "MARX1003G", "MARX1003G", "", "MARX1003G"},
		{"phy1002g", "PHY1002G(061B0211)", "PHY1002G", "061B0211", "PHY1002G（061B0211）"},
		{"ABC", "ABC（ABC）", "ABC", "", "ABC"},
	}
	for _, tc := range cases {
		gotCode, gotOld, gotDisp := parseDisplayCode(tc.kcdm, tc.xskcdm)
		if gotCode != tc.wantCode || gotOld != tc.wantOldCode || gotDisp != tc.wantDisplay {
			t.Errorf("parseDisplayCode(%q, %q) = (%q, %q, %q), want (%q, %q, %q)",
				tc.kcdm, tc.xskcdm, gotCode, gotOld, gotDisp, tc.wantCode, tc.wantOldCode, tc.wantDisplay)
		}
	}
}

func TestCleanWeeklyHours(t *testing.T) {
	cases := map[string]string{
		"2.0-2.0": "2.0-2.0",
		"0.0-10.": "0.0-10.0",
		"0.0-16.": "0.0-16.0",
		"+2":      "集中2周",
		"+1.5":    "集中1.5周",
		"":        "",
	}
	for in, want := range cases {
		if got := cleanWeeklyHours(in); got != want {
			t.Errorf("cleanWeeklyHours(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanGeneralGroupAndCerts(t *testing.T) {
	if got := cleanGeneralGroup("-"); got != "" {
		t.Fatalf("cleanGeneralGroup('-') = %q", got)
	}
	if got := cleanGeneralGroup(`思政类\军体类`); got != "思政类/军体类" {
		t.Fatalf("cleanGeneralGroup backslash = %q", got)
	}
	gotCerts := cleanCertTypes("美育类,心理健康类, 美育类")
	wantCerts := []string{"美育类", "心理健康类"}
	if !reflect.DeepEqual(gotCerts, wantCerts) {
		t.Fatalf("cleanCertTypes = %v, want %v", gotCerts, wantCerts)
	}
}

func TestParseTerm(t *testing.T) {
	code, label := parseTerm("2026-2027-2 (春夏)")
	if code != "2026-2027-2" || label != "2026-2027 春夏" {
		t.Fatalf("parseTerm = (%q, %q)", code, label)
	}
	code2, label2 := parseTerm("2026-2027-1")
	if code2 != "2026-2027-1" || label2 != "2026-2027 秋冬" {
		t.Fatalf("parseTerm fallback = (%q, %q)", code2, label2)
	}
}

func TestPickPrimaryOfferingPrefersRegularOverZhu(t *testing.T) {
	list := []cleanedOffering{
		{Code: "PHY1009GZ", Category: "通识必修", ProgramTags: []string{"竺院"}},
		{Code: "PHY1009G", Category: "通识必修"},
	}
	got := pickPrimaryOffering(list)
	if got.Code != "PHY1009G" {
		t.Fatalf("pickPrimaryOffering chose %q, want PHY1009G", got.Code)
	}
}
