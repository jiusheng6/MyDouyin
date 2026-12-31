package media

import (
	"bytes"
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// GStreamer's hardware decoders, which Linux plays HEVC and AV1 with: VA-API's
// (the va plugin's and the older vaapi's), NVDEC's and Vulkan's.
var (
	gstHEVCDecoders = []string{"vah265dec", "vaapih265dec", "nvh265dec", "vulkanh265dec"}
	gstAV1Decoders  = []string{"vaav1dec", "vaapiav1dec", "nvav1dec", "vulkanav1dec"}
)

// hwDecoders is which hardware decoders GStreamer has.
type hwDecoders struct{ hevc, av1 bool }

// hwDecodersFrom asks has about each hardware decoder element. playbin takes
// Vulkan's only where the user ranked them up, so they count only then.
func hwDecodersFrom(has func(element string) bool) hwDecoders {
	ranks := os.Getenv("GST_PLUGIN_FEATURE_RANK")
	plays := func(element string) bool {
		return has(element) && (!strings.HasPrefix(element, "vulkan") || gstRankedUp(ranks, element))
	}
	return hwDecoders{hevc: slices.ContainsFunc(gstHEVCDecoders, plays), av1: slices.ContainsFunc(gstAV1Decoders, plays)}
}

// gstRankedUp reports whether ranks, a GST_PLUGIN_FEATURE_RANK such as
// "vulkanh265dec:MAX,avdec_h264:NONE", gives element a rank above none.
func gstRankedUp(ranks, element string) bool {
	for entry := range strings.SplitSeq(ranks, ",") {
		name, rank, _ := strings.Cut(entry, ":")
		if strings.TrimSpace(name) == element {
			rank = strings.ToLower(strings.TrimSpace(rank))
			return rank != "" && rank != "0" && rank != "none"
		}
	}
	return false
}

// gstInspectHas reports whether gst-inspect-1.0's listing of a plugin, out,
// names element ("vah265dec: VA-API H.265 Decoder").
func gstInspectHas(out string) func(string) bool {
	return func(element string) bool { return strings.Contains(out, element+":") }
}

// gstInspectHEVCSink checks the input pad templates in gst-inspect-1.0 output.
func gstInspectHEVCSink(out string) bool {
	var sink, caps bool
	for line := range strings.Lines(out) {
		switch {
		case !strings.HasPrefix(line, "    "):
			sink = strings.HasPrefix(line, "  SINK template:")
			caps = false
		case !strings.HasPrefix(line, "      "):
			caps = sink && strings.TrimSpace(line) == "Capabilities:"
		case caps && strings.TrimSpace(line) == "video/x-h265":
			return true
		}
	}
	return false
}

// gstRegistryMagic opens every GStreamer registry cache (gstregistrybinary.h).
const gstRegistryMagic = "\xc0\xde\xf0\x0d"

// gstRegistryHas reports whether a GStreamer registry cache holds a feature
// named element. The cache stores a feature's name as its bytes and a NUL
// (gst_registry_chunks_save_const_string), not aligned, so the name stands
// between a byte no name has and the NUL. False for anything but a registry.
func gstRegistryHas(registry []byte) func(string) bool {
	return func(element string) bool {
		if !bytes.HasPrefix(registry, []byte(gstRegistryMagic)) {
			return false
		}
		needle := append([]byte(element), 0)
		for from := 0; ; {
			i := bytes.Index(registry[from:], needle)
			if i < 0 {
				return false
			}
			at := from + i
			if !isGstNameByte(registry[at-1]) {
				return true
			}
			from = at + 1
		}
	}
}

func isGstNameByte(b byte) bool {
	return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' || b == '_' || b == '-'
}

// gstRegistryPath is where GStreamer keeps its registry cache on a cpu
// (gstregistry.c): GST_REGISTRY_1_0, GST_REGISTRY, else
// registry.<cpu>.bin in the user's cache. Empty with no home to find it in.
func gstRegistryPath(getenv func(string) string, goarch string) string {
	if p := cmp.Or(getenv("GST_REGISTRY_1_0"), getenv("GST_REGISTRY")); p != "" {
		return p
	}
	cache := getenv("XDG_CACHE_HOME")
	if !filepath.IsAbs(cache) {
		home := getenv("HOME")
		if home == "" {
			return ""
		}
		cache = filepath.Join(home, ".cache")
	}
	// GStreamer names the file after meson's host_machine.cpu().
	cpu := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[goarch]
	return filepath.Join(cache, "gstreamer-1.0", "registry."+cmp.Or(cpu, goarch)+".bin")
}
