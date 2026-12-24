package cli

import "testing"

func TestShimVersionInfo(t *testing.T) {
	info, ok := ShimVersionInfo("1.8.0")
	if !ok || info.PiBase != "1.8.0" || info.Iteration != "0" || info.Full != "1.8.0" {
		t.Fatalf("info = %+v, %v", info, ok)
	}
	info, ok = ShimVersionInfo("1.8.0-3")
	if !ok || info.PiBase != "1.8.0" || info.Iteration != "3" || info.Full != "1.8.0-3" {
		t.Fatalf("info = %+v, %v", info, ok)
	}
	if _, ok := ShimVersionInfo("bad"); ok {
		t.Fatal("invalid version should fail")
	}
}
