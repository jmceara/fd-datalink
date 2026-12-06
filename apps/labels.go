package apps

import (
	"strings"

	"git.jonis.com.br/jmaurin/fd-datalink/message"
)

// LabelInfo describes one message label: its usual meaning in three languages
// and its category. Descriptions are the typical use (ARINC 618 and 620);
// airlines define many labels for their own purposes.
type LabelInfo struct {
	Label    string
	Category Category
	// Desc holds the description in en, pt and es.
	Desc [3]string
}

// labelTable lists the labels with a known use. It grows with the corpus; a
// label that is not here is CatOther.
var labelTable = []LabelInfo{
	{"_d", CatLink, [3]string{"General response (acknowledgement)", "Resposta geral (confirmação)", "Respuesta general (confirmación)"}},
	{"Q0", CatLink, [3]string{"Link test", "Teste de enlace", "Prueba de enlace"}},
	{"SA", CatLink, [3]string{"Media advisory (link state)", "Aviso de mídia (estado do enlace)", "Aviso de medios (estado del enlace)"}},
	{"SQ", CatLink, [3]string{"Ground station squitter", "Squitter de estação de solo", "Squitter de estación terrestre"}},
	{"5V", CatLink, [3]string{"Link / system message", "Mensagem de enlace / sistema", "Mensaje de enlace / sistema"}},
	{"H1", CatCompany, [3]string{"Message to/from a terminal (sublabel tells which)", "Mensagem de/para terminal (o sublabel diz qual)", "Mensaje de/hacia terminal (el sublabel indica cuál)"}},
	{"H2", CatWeather, [3]string{"Meteorological report", "Relatório meteorológico", "Informe meteorológico"}},
	{"5U", CatWeather, [3]string{"Weather request", "Pedido de meteorologia", "Solicitud meteorológica"}},
	{"15", CatPosition, [3]string{"Position report", "Relatório de posição", "Informe de posición"}},
	{"16", CatPosition, [3]string{"Position report", "Relatório de posição", "Informe de posición"}},
	{"22", CatPosition, [3]string{"Position report", "Relatório de posição", "Informe de posición"}},
	{"35", CatPosition, [3]string{"Position report (airline format)", "Relatório de posição (formato da companhia)", "Informe de posición (formato de la compañía)"}},
	{"QP", CatOOOI, [3]string{"Out (gate departure)", "Saída da posição (out)", "Salida de posición (out)"}},
	{"QQ", CatOOOI, [3]string{"Off (takeoff)", "Decolagem (off)", "Despegue (off)"}},
	{"QR", CatOOOI, [3]string{"On (landing)", "Pouso (on)", "Aterrizaje (on)"}},
	{"QS", CatOOOI, [3]string{"In (gate arrival)", "Chegada à posição (in)", "Llegada a posición (in)"}},
	{"5Z", CatCompany, [3]string{"Airline-designated downlink", "Mensagem da companhia (downlink)", "Mensaje de la compañía (enlace descendente)"}},
	{"80", CatCompany, [3]string{"Airline-defined text (often position or ETA)", "Texto definido pela companhia (posição ou ETA)", "Texto definido por la compañía (posición o ETA)"}},
	{"33", CatCompany, [3]string{"Airline-defined report (ETA)", "Relatório da companhia (ETA)", "Informe de la compañía (ETA)"}},
	{"13", CatCompany, [3]string{"Airline-defined crew message", "Mensagem da tripulação (companhia)", "Mensaje de la tripulación (compañía)"}},
	{"25", CatCompany, [3]string{"Airline-defined message", "Mensagem da companhia", "Mensaje de la compañía"}},
	{"44", CatCompany, [3]string{"Airline-defined encoded data", "Dados codificados da companhia", "Datos codificados de la compañía"}},
	{"B9", CatATC, [3]string{"Ground service request (terminal information, D-ATIS)", "Pedido de serviço de solo (informação terminal, D-ATIS)", "Solicitud de servicio de tierra (información terminal, D-ATIS)"}},
	{"HX", CatATC, [3]string{"Ground-originated text (ATIS, NOTAM, SIGMET)", "Texto originado em solo (ATIS, NOTAM, SIGMET)", "Texto originado en tierra (ATIS, NOTAM, SIGMET)"}},
	{"A6", CatATC, [3]string{"ADS-C uplink (FANS-1/A)", "ADS-C uplink (FANS-1/A)", "ADS-C enlace ascendente (FANS-1/A)"}},
	{"B6", CatATC, [3]string{"ADS-C downlink (FANS-1/A)", "ADS-C downlink (FANS-1/A)", "ADS-C enlace descendente (FANS-1/A)"}},
	{"AA", CatATC, [3]string{"CPDLC uplink (FANS-1/A)", "CPDLC uplink (FANS-1/A)", "CPDLC enlace ascendente (FANS-1/A)"}},
	{"BA", CatATC, [3]string{"CPDLC downlink (FANS-1/A)", "CPDLC downlink (FANS-1/A)", "CPDLC enlace descendente (FANS-1/A)"}},
	{"B0", CatATC, [3]string{"ATS facility notification / logon (AFN)", "Notificação de órgão ATS / logon (AFN)", "Notificación de dependencia ATS / logon (AFN)"}},
}

// sublabelTable describes the H1 sublabels (ARINC 620 terminal addressing).
var sublabelTable = []LabelInfo{
	{"M1", CatCompany, [3]string{"Flight management system message", "Mensagem do sistema de gerenciamento de voo (FMS)", "Mensaje del sistema de gestión de vuelo (FMS)"}},
	{"DF", CatEngine, [3]string{"Flight data acquisition unit report", "Relatório da unidade de aquisição de dados de voo", "Informe de la unidad de adquisición de datos de vuelo"}},
	{"CF", CatEngine, [3]string{"Central fault display / maintenance report", "Falhas centralizadas / relatório de manutenção", "Fallos centralizados / informe de mantenimiento"}},
	{"MD", CatATC, [3]string{"Flight plan and clearance request", "Pedido de plano de voo e autorização", "Solicitud de plan de vuelo y autorización"}},
}

var (
	labelIdx    = indexLabels(labelTable)
	sublabelIdx = indexLabels(sublabelTable)
)

func indexLabels(t []LabelInfo) map[string]*LabelInfo {
	m := make(map[string]*LabelInfo, len(t))
	for i := range t {
		m[t[i].Label] = &t[i]
	}
	return m
}

// LookupLabel returns the table entry of a label.
func LookupLabel(label string) (LabelInfo, bool) {
	if li, ok := labelIdx[label]; ok {
		return *li, true
	}
	return LabelInfo{}, false
}

// LookupSublabel returns the table entry of an H1 sublabel.
func LookupSublabel(sub string) (LabelInfo, bool) {
	if li, ok := sublabelIdx[sub]; ok {
		return *li, true
	}
	return LabelInfo{}, false
}

// Describe returns the description of a label in lang ("en", "pt", "es"),
// or an empty string for a label that is not in the table.
func Describe(label, sublabel, lang string) string {
	i := langIndex(lang)
	if label == "H1" && sublabel != "" {
		if li, ok := sublabelIdx[sublabel]; ok {
			return li.Desc[i]
		}
	}
	if li, ok := labelIdx[label]; ok {
		return li.Desc[i]
	}
	return ""
}

// Classify returns the category of a message. The label decides; for H1 the
// sublabel decides, and for the FMS sublabel (M1) the first word of the text
// refines it (a POS report is a position, PER is performance data).
func Classify(m message.Message) Category {
	if m.Label == "H1" {
		body := H1Body(m.Text)
		if m.Sublabel == "M1" {
			switch {
			case strings.HasPrefix(body, "POS"):
				return CatPosition
			case strings.HasPrefix(body, "PER"):
				return CatEngine
			case strings.HasPrefix(body, "CC1.") || strings.Contains(body, ".AT1.") || strings.Contains(body, ".CC1."):
				return CatATC
			case strings.HasPrefix(body, "AFN/") || strings.Contains(body, ".AFN/"):
				return CatATC
			}
		}
		if li, ok := sublabelIdx[m.Sublabel]; ok {
			return li.Category
		}
		return CatCompany
	}
	if li, ok := labelIdx[m.Label]; ok {
		return li.Category
	}
	return CatOther
}

// H1Body returns the text of an H1 message without its header ("- #" or "#",
// the two-character sublabel and the function letter). Text without that
// header is returned unchanged.
func H1Body(text string) string {
	t := text
	switch {
	case strings.HasPrefix(t, "- #"):
		t = t[3:]
	case strings.HasPrefix(t, "#"):
		t = t[1:]
	default:
		return text
	}
	if len(t) < 3 {
		return text
	}
	return t[3:]
}
