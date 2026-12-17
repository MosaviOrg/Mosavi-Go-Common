package apicontext

import "testing"

// Reuses the 13 cases of Mosavi-Group-Service `internal/pkg/apicontext/context_test.go`
// (10 main cases + 3 edge cases); only the import path is changed.

func TestParseUserAgent(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected UserAgentInfo
	}{
		{
			name:  "full User-Agent string",
			input: "Version/1.7.0 Build/264 OS/ios OSVersion/18.4 Device/iPhone15,2 Resolution/1179*2556 Env/98 Language/zh-Hans AppName/Mosavi BuildConfig/Release TimeZoneID/Asia/Tokyo TimeZone/UTC+09:00",
			expected: UserAgentInfo{
				Version:      "1.7.0",
				Build:        "264",
				OS:           "ios",
				OSVersion:    "18.4",
				Device:       "iPhone15,2",
				Resolution:   "1179*2556",
				Env:          "98",
				Language:     "zh-Hans",
				AppName:      "Mosavi",
				BuildConfig:  "Release",
				TimeZoneID:   "Asia/Tokyo",
				TimeZone:     "UTC+09:00",
				RawUserAgent: "Version/1.7.0 Build/264 OS/ios OSVersion/18.4 Device/iPhone15,2 Resolution/1179*2556 Env/98 Language/zh-Hans AppName/Mosavi BuildConfig/Release TimeZoneID/Asia/Tokyo TimeZone/UTC+09:00",
			},
		},
		{
			name:  "User-Agent with some fields",
			input: "Version/1.0.0 OS/android Device/Pixel5",
			expected: UserAgentInfo{
				Version:      "1.0.0",
				OS:           "android",
				Device:       "Pixel5",
				RawUserAgent: "Version/1.0.0 OS/android Device/Pixel5",
			},
		},
		{
			name:  "version only",
			input: "Version/2.0.0",
			expected: UserAgentInfo{
				Version:      "2.0.0",
				RawUserAgent: "Version/2.0.0",
			},
		},
		{
			name:  "empty string",
			input: "",
			expected: UserAgentInfo{
				RawUserAgent: "",
			},
		},
		{
			name:  "malformed (missing slash)",
			input: "Version 1.0.0 OS/ios",
			expected: UserAgentInfo{
				OS:           "ios",
				RawUserAgent: "Version 1.0.0 OS/ios",
			},
		},
		{
			name:  "contains extra spaces",
			input: "  Version/1.0.0   OS/ios  Device/iPhone14  ",
			expected: UserAgentInfo{
				Version:      "1.0.0",
				OS:           "ios",
				Device:       "iPhone14",
				RawUserAgent: "  Version/1.0.0   OS/ios  Device/iPhone14  ",
			},
		},
		{
			name:  "unknown keys are ignored",
			input: "Version/1.0.0 UnknownKey/value OS/ios",
			expected: UserAgentInfo{
				Version:      "1.0.0",
				OS:           "ios",
				RawUserAgent: "Version/1.0.0 UnknownKey/value OS/ios",
			},
		},
		{
			name:  "value contains special characters",
			input: "Version/1.0.0-beta Language/zh-Hans-CN TimeZone/UTC+08:00",
			expected: UserAgentInfo{
				Version:      "1.0.0-beta",
				Language:     "zh-Hans-CN",
				TimeZone:     "UTC+08:00",
				RawUserAgent: "Version/1.0.0-beta Language/zh-Hans-CN TimeZone/UTC+08:00",
			},
		},
		{
			name:  "empty value",
			input: "Version/ OS/ios Build/",
			expected: UserAgentInfo{
				OS:           "ios",
				RawUserAgent: "Version/ OS/ios Build/",
			},
		},
		{
			name:  "Android device example",
			input: "Version/1.5.2 Build/150 OS/android OSVersion/13 Device/SM-G998B Language/en AppName/Mosavi",
			expected: UserAgentInfo{
				Version:      "1.5.2",
				Build:        "150",
				OS:           "android",
				OSVersion:    "13",
				Device:       "SM-G998B",
				Language:     "en",
				AppName:      "Mosavi",
				RawUserAgent: "Version/1.5.2 Build/150 OS/android OSVersion/13 Device/SM-G998B Language/en AppName/Mosavi",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseUserAgent(tt.input)
			if got != tt.expected {
				t.Errorf("ParseUserAgent(%q) =\n  %+v\nwant\n  %+v", tt.input, got, tt.expected)
			}
		})
	}
}

// TestParseUserAgentEdgeCases covers the edge cases (3)
func TestParseUserAgentEdgeCases(t *testing.T) {
	tests := []struct {
		name  string
		input string
		check func(*testing.T, UserAgentInfo)
	}{
		{
			name:  "key/value pair with multiple slashes (keeps everything after the first delimiter)",
			input: "Version/1.0.0/extra OS/ios",
			check: func(t *testing.T, got UserAgentInfo) {
				// SplitN(s, "/", 2) keeps "1.0.0/extra" as the value
				if got.Version != "1.0.0/extra" {
					t.Errorf("Version = %q, want %q", got.Version, "1.0.0/extra")
				}
				if got.OS != "ios" {
					t.Errorf("OS = %q, want %q", got.OS, "ios")
				}
			},
		},
		{
			name:  "key without value (trailing slash)",
			input: "Version/",
			check: func(t *testing.T, got UserAgentInfo) {
				if got.Version != "" {
					t.Errorf("Version = %q, want empty", got.Version)
				}
				if got.RawUserAgent != "Version/" {
					t.Errorf("RawUserAgent = %q, want %q", got.RawUserAgent, "Version/")
				}
			},
		},
		{
			name:  "multiple consecutive spaces",
			input: "Version/1.0.0    OS/ios     Device/iPhone",
			check: func(t *testing.T, got UserAgentInfo) {
				if got.Version != "1.0.0" || got.OS != "ios" || got.Device != "iPhone" {
					t.Errorf("got %+v", got)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, ParseUserAgent(tt.input))
		})
	}
}
