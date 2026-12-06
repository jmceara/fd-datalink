package apps

import "strings"

// Country is the state of registry of an aircraft.
type Country struct {
	// ISO is the ISO 3166-1 alpha-2 code ("BR"); Name is the English name.
	// The interface turns the code into a localised name.
	ISO  string
	Name string
}

// nationality marks (ICAO Annex 7, Table of nationality marks), by prefix. A
// longer prefix wins over a shorter one.
var marks = map[string]Country{
	"A2": {"BW", "Botswana"}, "A3": {"TO", "Tonga"}, "A4O": {"OM", "Oman"}, "A5": {"BT", "Bhutan"},
	"A6": {"AE", "United Arab Emirates"}, "A7": {"QA", "Qatar"}, "A8": {"LR", "Liberia"},
	"A9C": {"BH", "Bahrain"}, "AP": {"PK", "Pakistan"},
	"B": {"CN", "China"}, "C": {"CA", "Canada"}, "C2": {"NR", "Nauru"}, "C3": {"AD", "Andorra"},
	"C5": {"GM", "Gambia"}, "C6": {"BS", "Bahamas"}, "C9": {"MZ", "Mozambique"}, "CC": {"CL", "Chile"},
	"CN": {"MA", "Morocco"}, "CP": {"BO", "Bolivia"}, "CS": {"PT", "Portugal"}, "CU": {"CU", "Cuba"},
	"CX": {"UY", "Uruguay"},
	"D":  {"DE", "Germany"}, "D2": {"AO", "Angola"}, "D4": {"CV", "Cabo Verde"}, "D6": {"KM", "Comoros"},
	"DQ": {"FJ", "Fiji"},
	"E3": {"ER", "Eritrea"}, "E5": {"CK", "Cook Islands"}, "E7": {"BA", "Bosnia and Herzegovina"},
	"EC": {"ES", "Spain"}, "EI": {"IE", "Ireland"}, "EJ": {"IE", "Ireland"}, "EK": {"AM", "Armenia"},
	"EP": {"IR", "Iran"}, "ER": {"MD", "Moldova"}, "ES": {"EE", "Estonia"}, "ET": {"ET", "Ethiopia"},
	"EW": {"BY", "Belarus"}, "EX": {"KG", "Kyrgyzstan"}, "EY": {"TJ", "Tajikistan"}, "EZ": {"TM", "Turkmenistan"},
	"F": {"FR", "France"}, "G": {"GB", "United Kingdom"}, "H4": {"SB", "Solomon Islands"},
	"HA": {"HU", "Hungary"}, "HB": {"CH", "Switzerland"}, "HC": {"EC", "Ecuador"}, "HH": {"HT", "Haiti"},
	"HI": {"DO", "Dominican Republic"}, "HK": {"CO", "Colombia"}, "HL": {"KR", "South Korea"},
	"HP": {"PA", "Panama"}, "HR": {"HN", "Honduras"}, "HS": {"TH", "Thailand"}, "HV": {"VA", "Vatican City"},
	"HZ": {"SA", "Saudi Arabia"},
	"I":  {"IT", "Italy"}, "J2": {"DJ", "Djibouti"}, "J3": {"GD", "Grenada"}, "J5": {"GW", "Guinea-Bissau"},
	"J6": {"LC", "Saint Lucia"}, "J7": {"DM", "Dominica"}, "J8": {"VC", "Saint Vincent and the Grenadines"},
	"JA": {"JP", "Japan"}, "JU": {"MN", "Mongolia"}, "JY": {"JO", "Jordan"},
	"LN": {"NO", "Norway"}, "LQ": {"AR", "Argentina"}, "LV": {"AR", "Argentina"}, "LW": {"AR", "Argentina"},
	"LX": {"LU", "Luxembourg"}, "LY": {"LT", "Lithuania"}, "LZ": {"BG", "Bulgaria"},
	"M": {"GB", "United Kingdom"}, "N": {"US", "United States"},
	"OB": {"PE", "Peru"}, "OD": {"LB", "Lebanon"}, "OE": {"AT", "Austria"}, "OH": {"FI", "Finland"},
	"OK": {"CZ", "Czechia"}, "OM": {"SK", "Slovakia"}, "OO": {"BE", "Belgium"}, "OY": {"DK", "Denmark"},
	"P": {"KP", "North Korea"}, "P2": {"PG", "Papua New Guinea"}, "P4": {"AW", "Aruba"},
	"PH": {"NL", "Netherlands"}, "PJ": {"CW", "Curaçao and Sint Maarten"}, "PK": {"ID", "Indonesia"},
	"PP": {"BR", "Brazil"}, "PR": {"BR", "Brazil"}, "PS": {"BR", "Brazil"}, "PT": {"BR", "Brazil"},
	"PU": {"BR", "Brazil"}, "PZ": {"SR", "Suriname"},
	"RA": {"RU", "Russia"}, "RF": {"RU", "Russia"}, "RDPL": {"LA", "Laos"},
	"S2": {"BD", "Bangladesh"}, "S5": {"SI", "Slovenia"}, "S7": {"SC", "Seychelles"}, "S9": {"ST", "São Tomé and Príncipe"},
	"SE": {"SE", "Sweden"}, "SP": {"PL", "Poland"}, "ST": {"SD", "Sudan"}, "SU": {"EG", "Egypt"}, "SX": {"GR", "Greece"},
	"T2": {"TV", "Tuvalu"}, "T3": {"KI", "Kiribati"}, "T7": {"SM", "San Marino"}, "T8A": {"PW", "Palau"},
	"TC": {"TR", "Türkiye"}, "TF": {"IS", "Iceland"}, "TG": {"GT", "Guatemala"}, "TI": {"CR", "Costa Rica"},
	"TJ": {"CM", "Cameroon"}, "TL": {"CF", "Central African Republic"}, "TN": {"CG", "Republic of the Congo"},
	"TR": {"GA", "Gabon"}, "TS": {"TN", "Tunisia"}, "TT": {"TD", "Chad"}, "TU": {"CI", "Côte d'Ivoire"},
	"TY": {"BJ", "Benin"}, "TZ": {"ML", "Mali"},
	"UK": {"UZ", "Uzbekistan"}, "UN": {"KZ", "Kazakhstan"}, "UR": {"UA", "Ukraine"},
	"V2": {"AG", "Antigua and Barbuda"}, "V3": {"BZ", "Belize"}, "V4": {"KN", "Saint Kitts and Nevis"},
	"V5": {"NA", "Namibia"}, "V6": {"FM", "Micronesia"}, "V7": {"MH", "Marshall Islands"}, "V8": {"BN", "Brunei"},
	"VH": {"AU", "Australia"}, "VN": {"VN", "Vietnam"}, "VP": {"GB", "United Kingdom (overseas territory)"},
	"VQ": {"GB", "United Kingdom (overseas territory)"}, "VT": {"IN", "India"},
	"XA": {"MX", "Mexico"}, "XB": {"MX", "Mexico"}, "XC": {"MX", "Mexico"}, "XT": {"BF", "Burkina Faso"},
	"XU": {"KH", "Cambodia"}, "XY": {"MM", "Myanmar"}, "XZ": {"MM", "Myanmar"},
	"YA": {"AF", "Afghanistan"}, "YI": {"IQ", "Iraq"}, "YJ": {"VU", "Vanuatu"}, "YK": {"SY", "Syria"},
	"YL": {"LV", "Latvia"}, "YN": {"NI", "Nicaragua"}, "YR": {"RO", "Romania"}, "YS": {"SV", "El Salvador"},
	"YU": {"RS", "Serbia"}, "YV": {"VE", "Venezuela"},
	"Z": {"ZW", "Zimbabwe"}, "Z3": {"MK", "North Macedonia"}, "ZA": {"AL", "Albania"}, "ZK": {"NZ", "New Zealand"},
	"ZL": {"NZ", "New Zealand"}, "ZM": {"NZ", "New Zealand"}, "ZP": {"PY", "Paraguay"},
	"ZS": {"ZA", "South Africa"}, "ZT": {"ZA", "South Africa"}, "ZU": {"ZA", "South Africa"},
	"3A": {"MC", "Monaco"}, "3B": {"MU", "Mauritius"}, "3C": {"GQ", "Equatorial Guinea"}, "3D": {"SZ", "Eswatini"},
	"3X": {"GN", "Guinea"}, "4K": {"AZ", "Azerbaijan"}, "4L": {"GE", "Georgia"}, "4O": {"ME", "Montenegro"},
	"4R": {"LK", "Sri Lanka"}, "4W": {"TL", "Timor-Leste"}, "4X": {"IL", "Israel"},
	"5A": {"LY", "Libya"}, "5B": {"CY", "Cyprus"}, "5H": {"TZ", "Tanzania"}, "5N": {"NG", "Nigeria"},
	"5R": {"MG", "Madagascar"}, "5T": {"MR", "Mauritania"}, "5U": {"NE", "Niger"}, "5V": {"TG", "Togo"},
	"5W": {"WS", "Samoa"}, "5X": {"UG", "Uganda"}, "5Y": {"KE", "Kenya"},
	"60": {"SO", "Somalia"}, "6O": {"SO", "Somalia"}, "6V": {"SN", "Senegal"}, "6W": {"SN", "Senegal"}, "6Y": {"JM", "Jamaica"},
	"7O": {"YE", "Yemen"}, "7P": {"LS", "Lesotho"}, "7Q": {"MW", "Malawi"}, "7T": {"DZ", "Algeria"},
	"8P": {"BB", "Barbados"}, "8Q": {"MV", "Maldives"}, "8R": {"GY", "Guyana"},
	"9A": {"HR", "Croatia"}, "9G": {"GH", "Ghana"}, "9H": {"MT", "Malta"}, "9J": {"ZM", "Zambia"},
	"9K": {"KW", "Kuwait"}, "9L": {"SL", "Sierra Leone"}, "9M": {"MY", "Malaysia"}, "9N": {"NP", "Nepal"},
	"9Q": {"CD", "DR Congo"}, "9S": {"CD", "DR Congo"}, "9U": {"BI", "Burundi"}, "9V": {"SG", "Singapore"},
	"9XR": {"RW", "Rwanda"}, "9Y": {"TT", "Trinidad and Tobago"},
}

// CountryOf returns the state of registry from an aircraft registration
// ("PR-MHZ", "N787AL", "JA8089"). The second result is false when the
// registration does not start with a known nationality mark; a flight number
// or a ground address is never taken for a registration (the mark must be
// followed by a hyphen, or, without a hyphen, by a digit).
func CountryOf(reg string) (Country, bool) {
	reg = strings.ToUpper(strings.TrimSpace(reg))
	if len(reg) < 2 || len(reg) > 10 {
		return Country{}, false
	}
	if i := strings.IndexByte(reg, '-'); i > 0 {
		prefix, rest := reg[:i], reg[i+1:]
		if rest == "" {
			return Country{}, false
		}
		return markCountry(prefix, rest)
	}
	// Without a hyphen: US "N" + digit, or a 2/3-letter mark + digit.
	if reg[0] == 'N' && reg[1] >= '0' && reg[1] <= '9' {
		return marks["N"], true
	}
	for n := 3; n >= 2; n-- {
		if len(reg) <= n {
			continue
		}
		if c, ok := marks[reg[:n]]; ok && reg[n] >= '0' && reg[n] <= '9' {
			return c, true
		}
	}
	return Country{}, false
}

// markCountry resolves the part before the hyphen, with the special cases of
// China (B), where Hong Kong, Macau and Taiwan have their own blocks.
func markCountry(prefix, rest string) (Country, bool) {
	if prefix == "B" && rest != "" {
		switch c := rest[0]; {
		case c == 'H' || c == 'K' || c == 'L':
			return Country{"HK", "Hong Kong"}, true
		case c == 'M':
			return Country{"MO", "Macao"}, true
		case len(rest) == 5 && c >= '0' && c <= '9':
			return Country{"TW", "Taiwan"}, true
		}
	}
	for n := min(len(prefix), 3); n >= 1; n-- {
		if c, ok := marks[prefix[:n]]; ok && n == len(prefix) {
			return c, true
		}
	}
	return Country{}, false
}
