package apicontext

import "strings"

// UserAgentInfo is the structured User-Agent (12 parsed fields + 1 raw field)
//
// Protocol format (the same as Mosavi-Group-Service parses):
//
//	Version/1.7.0 Build/264 OS/ios OSVersion/18.4 Device/iPhone15,2
//	Resolution/1179*2556 Env/98 Language/zh-Hans AppName/Mosavi
//	BuildConfig/Release TimeZoneID/Asia/Tokyo TimeZone/UTC+09:00
//
// Fields are separated by a space ` ` and key/value by `/`; missing fields degrade to empty strings and no error is returned.
//
// When parsing fails only RawUserAgent is non-zero (e.g. a standard browser UA); callers can fall back to
// ApiContext.GetRawUserAgent().
type UserAgentInfo struct {
	Version      string // "1.7.0"
	Build        string // "264"
	OS           string // "ios" | "android"
	OSVersion    string // "18.4"
	Device       string // "iPhone15,2"
	Resolution   string // "1179*2556"
	Env          string // environment identifier
	Language     string // "zh-Hans"
	AppName      string // "Mosavi"
	BuildConfig  string // "Release" | "Debug"
	TimeZoneID   string // "Asia/Tokyo"
	TimeZone     string // "UTC+09:00"
	RawUserAgent string // raw UA (the only non-zero field when parsing fails)
}

// User-Agent protocol delimiters
const (
	uaFieldDelim    = " " // delimiter between fields
	uaKeyValueDelim = "/" // delimiter between key and value
)

// User-Agent key constants
const (
	uaKeyVersion     = "Version"
	uaKeyBuild       = "Build"
	uaKeyOS          = "OS"
	uaKeyOSVersion   = "OSVersion"
	uaKeyDevice      = "Device"
	uaKeyResolution  = "Resolution"
	uaKeyEnv         = "Env"
	uaKeyLanguage    = "Language"
	uaKeyAppName     = "AppName"
	uaKeyBuildConfig = "BuildConfig"
	uaKeyTimeZoneID  = "TimeZoneID"
	uaKeyTimeZone    = "TimeZone"
)

// ParseUserAgent parses a User-Agent in the custom protocol format
//
// Rules:
//   - split fields on spaces, then split key/value on the slash (first slash only)
//   - fields without a slash are ignored
//   - unknown keys are ignored
//   - with multiple slashes (e.g. "Version/1.0/extra") the value keeps "1.0/extra"
//   - no error is returned; in the worst case only RawUserAgent is non-zero
func ParseUserAgent(raw string) UserAgentInfo {
	result := UserAgentInfo{
		RawUserAgent: raw,
	}

	for _, part := range strings.Split(raw, uaFieldDelim) {
		kv := strings.SplitN(part, uaKeyValueDelim, 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.TrimSpace(kv[0])
		value := strings.TrimSpace(kv[1])

		switch key {
		case uaKeyVersion:
			result.Version = value
		case uaKeyBuild:
			result.Build = value
		case uaKeyOS:
			result.OS = value
		case uaKeyOSVersion:
			result.OSVersion = value
		case uaKeyDevice:
			result.Device = value
		case uaKeyResolution:
			result.Resolution = value
		case uaKeyEnv:
			result.Env = value
		case uaKeyLanguage:
			result.Language = value
		case uaKeyAppName:
			result.AppName = value
		case uaKeyBuildConfig:
			result.BuildConfig = value
		case uaKeyTimeZoneID:
			result.TimeZoneID = value
		case uaKeyTimeZone:
			result.TimeZone = value
		}
	}

	return result
}
