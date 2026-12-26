package site

import (
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/gotry-io/webb/internal/address"
)

// Key is what two addresses of one page have in common (docs/design/crawling.md, Each
// page once).
func Key(u *url.URL, ignoreQuery bool) string {
	host := bare(u.Host)
	p := strings.TrimSuffix(u.EscapedPath(), "/")
	p = strings.TrimSuffix(strings.TrimSuffix(p, "/index.html"), "/index.htm")
	if ignoreQuery || u.RawQuery == "" {
		return host + p
	}
	query := u.Query()
	for name := range query {
		if address.Tracks(name) {
			delete(query, name)
		}
	}
	if len(query) == 0 {
		return host + p
	}
	return host + p + "?" + query.Encode() // sorted by name
}

// bare is a host without www.
func bare(host string) string { return strings.TrimPrefix(host, "www.") }

// domain is the domain a host is registered under, or the host itself.
func domain(host string) string {
	if d, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return d
	}
	return host
}

// files are the extensions of what is no page and no document.
var files = map[string]bool{}

func init() {
	for ext := range strings.FieldsSeq(`png jpg jpeg gif svg webp avif ico bmp tif tiff mp3 mp4 m4a m4v mov avi mkv webm wav ogg flac
		zip gz tgz tar rar 7z bz2 xz dmg pkg exe msi deb rpm apk iso jar whl woff woff2 ttf otf eot css js mjs map wasm`) {
		files["."+ext] = true
	}
}

func isFile(u *url.URL) bool { return files[strings.ToLower(path.Ext(u.Path))] }
