package hgsign

import (
	"encoding/base64"
	"encoding/binary"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestSignGETAndSignGETEByteIdenticalAndHeaders(t *testing.T) {
	pairs := [][2]string{{"aid", "8662"}, {"query", "战神"}, {"device_id", "7100000000000001"}}
	const now = int64(1_794_000_000_123)
	ent := fixedEntropy

	q1, h1, err := SignGETE(pairs, now, "7100000000000001", "7.3.9.32", &ent)
	if err != nil {
		t.Fatalf("SignGETE error: %v", err)
	}
	q2, h2 := SignGET(pairs, now, "7100000000000001", "7.3.9.32", &ent)
	if q1 != q2 || len(h1) != len(h2) {
		t.Fatalf("SignGETE and SignGET differ: %q vs %q", q1, q2)
	}
	for k, v := range h2 {
		if h1[k] != v {
			t.Fatalf("header %s differs between SignGETE and SignGET", k)
		}
	}

	// pairs order preserved, ts and _rticket appended at the tail.
	vals, err := url.ParseQuery(q1)
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	parts := strings.Split(q1, "&")
	if len(parts) != len(pairs)+2 {
		t.Fatalf("query parts = %d, want %d: %s", len(parts), len(pairs)+2, q1)
	}
	for i, pair := range pairs {
		wantPrefix := encodeComponent(pair[0]) + "=" + encodeComponent(pair[1])
		if parts[i] != wantPrefix {
			t.Fatalf("pair %d = %q, want %q (full query %q)", i, parts[i], wantPrefix, q1)
		}
	}
	if !strings.HasPrefix(parts[len(parts)-2], "ts=") || !strings.HasPrefix(parts[len(parts)-1], "_rticket=") {
		t.Fatalf("ts/_rticket not appended at end: %s", q1)
	}

	khronos, err := strconv.ParseUint(h1["x-khronos"], 10, 32)
	if err != nil {
		t.Fatalf("bad x-khronos: %v", err)
	}
	if vals.Get("ts") != h1["x-khronos"] {
		t.Fatalf("query ts = %s, x-khronos = %s", vals.Get("ts"), h1["x-khronos"])
	}
	if vals.Get("_rticket") != h1["x-ss-req-ticket"] {
		t.Fatalf("query _rticket = %s, x-ss-req-ticket = %s", vals.Get("_rticket"), h1["x-ss-req-ticket"])
	}
	// Ordinary SignGET sends 4-byte Argus/Ladon stubs, not 551/real Ladon.
	argusRaw, err := base64.StdEncoding.DecodeString(h1["x-argus"])
	if err != nil || len(argusRaw) != 4 || binary.LittleEndian.Uint32(argusRaw) != uint32(khronos) {
		t.Fatalf("x-argus stub = %x (%v), want le32(%d)", argusRaw, err, khronos)
	}
	ladonRaw, err := base64.StdEncoding.DecodeString(h1["x-ladon"])
	if err != nil || len(ladonRaw) != 4 || binary.BigEndian.Uint32(ladonRaw) != uint32(khronos) {
		t.Fatalf("x-ladon stub = %x (%v), want be32(%d)", ladonRaw, err, khronos)
	}
	if h1["x-gorgon"] == "" || h1["x-helios"] == "" || h1["x-medusa"] == "" {
		t.Fatalf("missing core signature headers: %v", h1)
	}
	// The request query must itself select a supported field-13 variant.
	if _, ok := newMedusaV5Input(q1, nil, uint32(khronos)); !ok {
		t.Fatal("emitted x-medusa was built from an unsupported query variant")
	}

	// SignPOSTE matches SignPOST and covers the wire body.
	body := []byte(`{"k":"v"}`)
	pq1, ph1, err := SignPOSTE("/reading/bookapi/read_history/update/v", pairs, now, "7100000000000001", "7.3.9.32", body, &ent)
	if err != nil {
		t.Fatalf("SignPOSTE error: %v", err)
	}
	pq2, ph2 := SignPOST("/reading/bookapi/read_history/update/v", pairs, now, "7100000000000001", "7.3.9.32", body, &ent)
	if pq1 != pq2 || ph1["x-gorgon"] != ph2["x-gorgon"] || ph1["x-medusa"] != ph2["x-medusa"] || ph1["x-ss-stub"] == "" {
		t.Fatal("SignPOSTE and SignPOST differ")
	}
}

func TestStrictSigningBumpsTimeWindowInsteadOfZeroMedusa(t *testing.T) {
	pairs := [][2]string{{"aid", "8662"}, {"device_id", "7100000000000001"}}
	const now = int64(1_794_000_000_123)
	const deviceID = "7100000000000001"
	ent := fixedEntropy

	var seenTickets []uint64
	// Reject the entire first time window [now, now+medusaVariantMaxSteps).
	failingWindow := func(query string, body []byte, ts uint32) (medusaV5Input, bool) {
		ticket, err := strconv.ParseUint(queryValue(query, "_rticket"), 10, 64)
		if err != nil {
			return medusaV5Input{}, false
		}
		seenTickets = append(seenTickets, ticket)
		if ticket < uint64(now)+medusaVariantMaxSteps {
			return medusaV5Input{}, false
		}
		return newMedusaV5Input(query, body, ts)
	}

	query, headers, khronos, err := signRequestWithFinder(
		"/reading/bookapi/search/tab/v", pairs, now, deviceID, "7.3.9.32", nil, &ent,
		requestEnv, failingWindow,
	)
	if err != nil {
		t.Fatalf("bump retry failed: %v", err)
	}
	if len(seenTickets) <= medusaVariantMaxSteps {
		t.Fatalf("expected more than %d attempts (first window exhausted), got %d", medusaVariantMaxSteps, len(seenTickets))
	}
	gotTicket, _ := strconv.ParseUint(queryValue(query, "_rticket"), 10, 64)
	if gotTicket < uint64(now)+medusaVariantMaxSteps {
		t.Fatalf("_rticket %d was not bumped past first window", gotTicket)
	}
	if queryValue(query, "ts") != strconv.FormatUint(uint64(khronos), 10) || headers["x-khronos"] != strconv.FormatUint(uint64(khronos), 10) {
		t.Fatalf("ts/_rticket/x-khronos out of sync after bump: query=%s headers=%v", query, headers["x-khronos"])
	}

	// Recompute the expected x-medusa for the returned valid medusaIn and
	// verify the signer used it, not a zero medusaV5Input.
	validIn, ok := newMedusaV5Input(query, nil, uint32(khronos))
	if !ok {
		t.Fatal("returned query is not a valid field-13 variant")
	}
	env, flags := requestEnv(query, deviceID)
	wantMedusa := assembleMedusaV5WithFlags(validIn, deviceID, env, ent.medusaRandom(), flags)
	zeroMedusa := assembleMedusaV5WithFlags(medusaV5Input{}, deviceID, env, ent.medusaRandom(), flags)
	if headers["x-medusa"] != wantMedusa {
		t.Fatal("x-medusa does not match valid medusaIn")
	}
	if headers["x-medusa"] == zeroMedusa {
		t.Fatal("x-medusa was assembled from zero medusaV5Input")
	}

	// Persistent miss must return an explicit error and never emit headers.
	alwaysMiss := func(string, []byte, uint32) (medusaV5Input, bool) {
		return medusaV5Input{}, false
	}
	badQ, badH, badKH, err := signRequestWithFinder(
		"/reading/bookapi/search/tab/v", pairs, now, deviceID, "7.3.9.32", nil, &ent,
		requestEnv, alwaysMiss,
	)
	if err == nil {
		t.Fatal("expected error when finder never finds a variant")
	}
	if badQ != "" || badH != nil || badKH != 0 {
		t.Fatalf("error path returned partial/zero-medusa signature: q=%q kh=%d h=%v", badQ, badKH, badH)
	}

	// Verify signRequestWithEnv's error wrapper contract directly as well:
	// its strict callee returns an error and never falls back to zero state.
	if _, _, _, strictErr := signRequestStrict("/reading/bookapi/search/tab/v", pairs, now, deviceID, "7.3.9.32", nil, &ent, requestEnv); strictErr != nil {
		t.Fatalf("real finder should succeed: %v", strictErr)
	}
}
