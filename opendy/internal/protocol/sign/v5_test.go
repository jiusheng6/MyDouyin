package sign

import "testing"

// Vectors produced by libmetasec_ml.so v04.10.05 (Douyin 41.7.0) via unidbg.
func TestHeliosV5MatchesSDK(t *testing.T) {
	cases := []struct {
		khronos uint32
		random  uint32
		want    string
	}{
		{1798474908, 713057497, "2WSAKoBRnViKOUUpQn6jdlDJkUHoWCEAJGXGttb6q5ESmB0F"},
		{1798474778, 1335875151, "T9afT2qhOT6KbE+ijLKGuVHRSXDrgxkuEOf1SfwcHp3ze2pS"},
		{1798475216, 1209731750, "pgobSPe8RWaCsq9cA3hfig/3Z2P3Eq4P6/iqfjq8IEoJp1dE"},
	}
	for _, tc := range cases {
		if got := HeliosV5(tc.khronos, tc.random); got != tc.want {
			t.Errorf("HeliosV5(%d, %d) = %q, want %q", tc.khronos, tc.random, got, tc.want)
		}
	}
}

func TestGorgonV5MatchesSDK(t *testing.T) {
	query := "aid=1128&version_name=41.7.0&device_id=3427603613533899&iid=3427603613537995&ts=1798470600&_rticket=1798470600123"
	flags := [2]byte{0x08, 0x10}
	cases := []struct {
		khronos uint32
		want    string
	}{
		{1798474908, "8404a0f108103da442f377689142e0491c1469937eb8203c33bc"},
		{1798475216, "8404a0f108103da442f377689142e0491c1469937eb820bc099f"},
		{1798474778, "8404a0f108103da442f377689142e0491c1469937eb8203c52aa"},
	}
	for _, tc := range cases {
		if got := GorgonV5(query, nil, false, tc.khronos, 0xf1a0, flags); got != tc.want {
			t.Errorf("GorgonV5(%d) = %q, want %q", tc.khronos, got, tc.want)
		}
	}
}

func TestArgusV5(t *testing.T) {
	// khronos 1798474908 = 0x6b32a59c -> base64(le32) must decode back to khronos.
	if got := ArgusV5(1798474908); got != "nIwyaw==" {
		t.Fatalf("ArgusV5 = %q, want nIwyaw==", got)
	}
}
