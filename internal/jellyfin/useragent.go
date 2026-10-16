package jellyfin

import (
	"strings"
)

// DescribeUserAgent turns a browser/player User-Agent into a short, human
// readable label such as "Chrome on macOS" or "VLC on Windows". It is used
// as the Jellyfin device name so dashboards (Jellyfin, Tracearr, ...) show
// what kind of player a share viewer is using. Unknown agents degrade to
// "Web player".
func DescribeUserAgent(ua string) string {
	app := describeApp(ua)
	os := describeOS(ua)

	switch {
	case app != "" && os != "":
		return app + " on " + os
	case app != "":
		return app
	case os != "":
		return "Web player on " + os
	default:
		return "Web player"
	}
}

func describeApp(ua string) string {
	has := func(s string) bool { return strings.Contains(ua, s) }
	switch {
	case ua == "":
		return ""
	case has("VLC"):
		return "VLC"
	case has("IINA"):
		return "IINA"
	case has("mpv") || has("libmpv"):
		return "mpv"
	case has("Kodi"):
		return "Kodi"
	case has("Lavf"):
		return "ffmpeg"
	case has("Edg/") || has("EdgA/") || has("EdgiOS/"):
		return "Edge"
	case has("OPR/") || has("Opera"):
		return "Opera"
	case has("SamsungBrowser"):
		return "Samsung Internet"
	case has("Firefox/") || has("FxiOS/"):
		return "Firefox"
	case has("CriOS/"):
		return "Chrome"
	case has("Chrome/") || has("Chromium/"):
		return "Chrome"
	case has("Safari/") || has("AppleCoreMedia"):
		return "Safari"
	default:
		return ""
	}
}

func describeOS(ua string) string {
	has := func(s string) bool { return strings.Contains(ua, s) }
	switch {
	case has("Windows"):
		return "Windows"
	case has("Android"):
		return "Android"
	case has("iPhone") || has("iPad") || has("iPod"):
		return "iOS"
	case has("Mac OS X") || has("Macintosh"):
		return "macOS"
	case has("CrOS"):
		return "ChromeOS"
	case has("Linux"):
		return "Linux"
	default:
		return ""
	}
}

// sanitizeHeaderValue keeps a device name safe to embed as a quoted value
// inside the MediaBrowser Authorization header: ASCII only, no quotes or
// commas (both are delimiters in that header).
func sanitizeHeaderValue(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '"' || r == ',' || r == '\\':
			continue
		case r < 0x20 || r > 0x7e:
			continue
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
