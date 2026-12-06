package ktory

import (
	_ "embed"
	"strings"
)

//go:embed data/licenses/mygo.txt
var myGoLicense string

//go:embed data/UNICODE-LICENSE.txt
var unicodeLicense string

//go:embed data/licenses/apache-2.0.txt
var apacheLicense string

//go:embed data/licenses/go-text-typesetting.txt
var typesettingLicense string

//go:embed data/licenses/oggvorbis.txt
var oggVorbisLicense string

//go:embed data/licenses/go.txt
var goLicense string

// EmbeddedLicenses returns notices for the code and data distributed with the editor.
func EmbeddedLicenses() []struct{ NameKey, Text string } {
	// A Windows checkout may turn the embedded files' line ends into CRLF.
	lf := func(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }
	return []struct{ NameKey, Text string }{
		{"settingsLicenseMyGo", lf(myGoLicense)},
		{"settingsLicenseUnihan", lf(unicodeLicense)},
		{"settingsLicenseCLDR", lf(unicodeLicense)},
		{"settingsLicenseApache", lf(apacheLicense)},
		{"settingsLicenseTypesetting", lf(typesettingLicense)},
		{"settingsLicenseOgg", lf(oggVorbisLicense)},
		{"settingsLicenseGo", lf(goLicense)},
	}
}
