package update

import "testing"

func TestCompareVersions(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"v1.10.2", "v1.10.1", 1}, {"v1.10.1", "v1.9.0", 1}, {"v1.9.0", "v1.10.1", -1},
		{"v1.0.0-rc.2", "v1.0.0-rc.10", -1}, {"v1.0.0-rc.1", "v1.0.0", -1},
		{"v1.0.0+one", "v1.0.0+two", 0}, {"v99999999999999999999.0.0", "v2.0.0", 1},
	} {
		got, err := CompareVersions(tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Errorf("CompareVersions(%q,%q) = %d, %v; want %d", tc.a, tc.b, got, err, tc.want)
		}
	}
	for _, v := range []string{"1.0.0", "v01.0.0", "v1.0.0-01", "v1.0", "v1.0.0-"} {
		if _, err := CompareVersions(v, "v1.0.0"); err == nil {
			t.Errorf("accepted invalid tag %q", v)
		}
	}
}
