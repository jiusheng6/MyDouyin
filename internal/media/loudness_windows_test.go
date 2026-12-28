//go:build windows

package media

import (
	"math"
	"testing"
)

// The session meters after the engine's volume, so the leveler must see the
// source's peak, not the turned-down one: a stream peaking at full scale
// behind the leveler's own cut is still loud, and stays cut.
func TestRecoverSourcePeakKeepsLevelStable(t *testing.T) {
	t.Parallel()
	s := NewScalarLeveler(LoudnessMeta{})
	vol := 1.0
	for range 200 { // 10 s at the meter's 20 Hz
		vol = s.EffectiveVolume(1, true)
		s.ObservePeak(recoverSourcePeak(1.0*vol, vol), meterEvery)
	}
	want := dbToLinear(scalarGainDB(-scalarCrestDB))
	if math.Abs(linearToDB(vol/want)) > 0.5 {
		t.Errorf("settled at %.1f dB, want %.1f dB", linearToDB(vol), linearToDB(want))
	}
	// #1126: at 15% a quiet stream is lifted, and the loop settles on the
	// gain its source needs even though the session meters a tick behind
	// each volume change, as levelLocked steps it.
	const userVol, source = 0.15, 0.38 // -8.4 dBFS peaks, read as -20.4 LUFS
	s = NewScalarLeveler(LoudnessMeta{})
	applied := s.EffectiveVolume(userVol, true)
	engine, metered := applied, applied
	var peakDB float64
	for range 600 { // 30 s
		observed := source * engine // what played through last tick's volume
		engine = applied
		s.ObservePeak(recoverSourcePeak(observed, metered), meterEvery)
		if v := s.EffectiveVolume(userVol, true); math.Abs(linearToDB(v/applied)) >= 0.1 {
			applied, metered = v, v
		}
		peakDB = max(peakDB, linearToDB(applied/userVol))
	}
	wantDB := -14 - (linearToDB(source) - scalarCrestDB)
	if got := linearToDB(applied / userVol); math.Abs(got-wantDB) > 0.2 || peakDB > wantDB+0.2 {
		t.Errorf("15%% quiet stream settled at %+.2f dB (peak %+.2f), want %+.2f without overshoot", got, peakDB, wantDB)
	}
	for _, c := range []struct{ observed, vol, want float64 }{
		{0.25, 0.5, 0.5},
		{0.9, 0.3, 1},        // held at 0 dBFS so transition lag never creates phantom > 0 dBFS peaks (#464)
		{0.001, 0.005, 0},    // the volume too low to tell
		{math.NaN(), 0.5, 0}, // a meter's garbage
	} {
		if got := recoverSourcePeak(c.observed, c.vol); got != c.want {
			t.Errorf("recoverSourcePeak(%g, %g) = %g, want %g", c.observed, c.vol, got, c.want)
		}
	}
}
