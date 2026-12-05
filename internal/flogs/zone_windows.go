//go:build windows

package flogs

import "golang.org/x/sys/windows/registry"

// windowsZones maps Windows time zone keys to IANA names (CLDR's windowsZones, the zones players are likely in).
var windowsZones = map[string]string{
	"UTC":                            "UTC",
	"GMT Standard Time":              "Europe/London",
	"Greenwich Standard Time":        "Atlantic/Reykjavik",
	"W. Europe Standard Time":        "Europe/Berlin",
	"Central Europe Standard Time":   "Europe/Budapest",
	"Central European Standard Time": "Europe/Warsaw",
	"Romance Standard Time":          "Europe/Paris",
	"FLE Standard Time":              "Europe/Helsinki",
	"GTB Standard Time":              "Europe/Bucharest",
	"E. Europe Standard Time":        "Europe/Chisinau",
	"Kaliningrad Standard Time":      "Europe/Kaliningrad",
	"Belarus Standard Time":          "Europe/Minsk",
	"Russian Standard Time":          "Europe/Moscow",
	"Volgograd Standard Time":        "Europe/Volgograd",
	"Russia Time Zone 3":             "Europe/Samara",
	"Ekaterinburg Standard Time":     "Asia/Yekaterinburg",
	"Omsk Standard Time":             "Asia/Omsk",
	"N. Central Asia Standard Time":  "Asia/Novosibirsk",
	"North Asia Standard Time":       "Asia/Krasnoyarsk",
	"North Asia East Standard Time":  "Asia/Irkutsk",
	"Yakutsk Standard Time":          "Asia/Yakutsk",
	"Vladivostok Standard Time":      "Asia/Vladivostok",
	"Magadan Standard Time":          "Asia/Magadan",
	"Turkey Standard Time":           "Europe/Istanbul",
	"Israel Standard Time":           "Asia/Jerusalem",
	"Georgian Standard Time":         "Asia/Tbilisi",
	"Caucasus Standard Time":         "Asia/Yerevan",
	"Azerbaijan Standard Time":       "Asia/Baku",
	"West Asia Standard Time":        "Asia/Tashkent",
	"Central Asia Standard Time":     "Asia/Almaty",
	"India Standard Time":            "Asia/Kolkata",
	"China Standard Time":            "Asia/Shanghai",
	"Taipei Standard Time":           "Asia/Taipei",
	"Singapore Standard Time":        "Asia/Singapore",
	"Korea Standard Time":            "Asia/Seoul",
	"Tokyo Standard Time":            "Asia/Tokyo",
	"AUS Eastern Standard Time":      "Australia/Sydney",
	"New Zealand Standard Time":      "Pacific/Auckland",
	"Atlantic Standard Time":         "America/Halifax",
	"Eastern Standard Time":          "America/New_York",
	"Central Standard Time":          "America/Chicago",
	"Mountain Standard Time":         "America/Denver",
	"US Mountain Standard Time":      "America/Phoenix",
	"Pacific Standard Time":          "America/Los_Angeles",
	"Alaskan Standard Time":          "America/Anchorage",
	"Hawaiian Standard Time":         "Pacific/Honolulu",
	"E. South America Standard Time": "America/Sao_Paulo",
	"Argentina Standard Time":        "America/Buenos_Aires",
}

// systemZone is the IANA name of Windows' time zone setting, "" when it is not one of windowsZones.
func systemZone() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\TimeZoneInformation`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	name, _, err := k.GetStringValue("TimeZoneKeyName")
	if err != nil {
		return ""
	}
	return windowsZones[name]
}
