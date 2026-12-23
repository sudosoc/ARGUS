// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package geo

import "testing"

func TestParseNominatim(t *testing.T) {
	arr := `[{"lat":"30.0444","lon":"31.2357","display_name":"Cairo, Egypt","addresstype":"city",
	  "address":{"city":"Cairo","state":"Cairo Governorate","country":"Egypt","country_code":"eg"}}]`
	p := parseNominatim([]byte(arr))
	if p == nil || p.City != "Cairo" || p.CountryCode != "EG" || p.Lat != 30.0444 {
		t.Fatalf("%+v", p)
	}
	obj := `{"lat":"48.85","lon":"2.35","display_name":"France","addresstype":"country","address":{"country":"France","country_code":"fr"}}`
	if p := parseNominatim([]byte(obj)); p == nil || p.CountryCode != "FR" || p.City != "" {
		t.Fatalf("object form: %+v", p)
	}
	for _, bad := range []string{``, `[]`, `{}`, `null`, `[{"lat":"x","lon":"2"}]`, `[{"lat":"1","lon":""}]`, `<html>429</html>`, `{"error":"Unable to geocode"}`} {
		if p := parseNominatim([]byte(bad)); p != nil {
			t.Errorf("%q -> %+v, want nil", bad, p)
		}
	}
}
