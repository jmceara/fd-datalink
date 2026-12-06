package apps

// Category groups labels by what the message is for.
type Category string

// Categories. The empty string is never returned: an unknown label is CatOther.
const (
	CatPosition Category = "position" // position and progress reports
	CatWeather  Category = "weather"  // weather requests, reports, METAR/TAF/ATIS
	CatATC      Category = "atc"      // clearances, ATC, FANS, ground services
	CatOOOI     Category = "oooi"     // out, off, on, in times
	CatCompany  Category = "company"  // airline text and operations
	CatEngine   Category = "engine"   // engine and aircraft systems, maintenance
	CatLoad     Category = "load"     // load, weight and balance, fuel
	CatLink     Category = "link"     // link control, tests, acknowledgements
	CatOther    Category = "other"    // label not in the table
)

// Categories lists every category in display order.
var Categories = []Category{CatPosition, CatWeather, CatATC, CatOOOI, CatCompany, CatEngine, CatLoad, CatLink, CatOther}

// Valid reports whether c is one of the known categories.
func (c Category) Valid() bool {
	for _, k := range Categories {
		if k == c {
			return true
		}
	}
	return false
}

// Names of the categories per language (en, pt, es), for filters and badges.
var categoryNames = map[Category][3]string{
	CatPosition: {"Position", "Posição", "Posición"},
	CatWeather:  {"Weather", "Meteorologia", "Meteorología"},
	CatATC:      {"ATC and clearances", "Controle e autorizações", "Control y autorizaciones"},
	CatOOOI:     {"OOOI times", "Tempos OOOI", "Tiempos OOOI"},
	CatCompany:  {"Company text", "Texto da companhia", "Texto de la compañía"},
	CatEngine:   {"Engine and systems", "Motor e sistemas", "Motor y sistemas"},
	CatLoad:     {"Load and weight", "Carga e peso", "Carga y peso"},
	CatLink:     {"Link control", "Controle do enlace", "Control del enlace"},
	CatOther:    {"Other", "Outros", "Otros"},
}

// Name returns the category name in lang ("en", "pt" or "es"; anything else
// gives English).
func (c Category) Name(lang string) string {
	n, ok := categoryNames[c]
	if !ok {
		n = categoryNames[CatOther]
	}
	return n[langIndex(lang)]
}

func langIndex(lang string) int {
	switch lang {
	case "pt":
		return 1
	case "es":
		return 2
	}
	return 0
}
