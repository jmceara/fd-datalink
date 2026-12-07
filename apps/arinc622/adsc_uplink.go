package arinc622

import "fmt"

// ADS-C uplinks (FANS-1/A, ARINC 745): contract requests and cancellations. The tags and the layout of each group
// were read from libacars (MIT; see THIRD_PARTY_NOTICES.md); the code is a new implementation.

// ADSCContract is the content of a contract request (periodic, event or emergency periodic): its number and the
// groups requested.
type ADSCContract struct {
	Contract int
	Groups   []ADSCTag
}

// ADSCContractNum is a group that names a contract (cancel contract, cancel emergency mode).
type ADSCContractNum struct{ Contract int }

// ADSCModulus asks for a group in one report out of Modulus (flight ID, predicted route, reference and meteo data,
// airframe ID).
type ADSCModulus struct{ Modulus int }

// ADSCInterval is the reporting interval of a periodic contract, in seconds.
type ADSCInterval struct{ Seconds int }

// ADSCLateralDeviation asks for a report when the lateral deviation exceeds ThresholdNM.
type ADSCLateralDeviation struct{ ThresholdNM float64 }

// ADSCVerticalSpeed asks for a report when the vertical speed passes ThresholdFpm (sign: climb or descent).
type ADSCVerticalSpeed struct{ ThresholdFpm int }

// ADSCAltitudeRange asks for a report when the altitude leaves the range.
type ADSCAltitudeRange struct{ CeilingFt, FloorFt int }

// ADSCIntent asks for the aircraft intent group in one report out of Modulus, projected ProjectionMin minutes.
type ADSCIntent struct{ Modulus, ProjectionMin int }

var adscUplinkNames = map[int]string{
	1: "Cancel all contracts and terminate connection", 2: "Cancel contract", 6: "Cancel emergency mode",
	7: "Periodic contract request", 8: "Event contract request", 9: "Emergency periodic contract request",
}

var adscRequestNames = map[int]string{
	10: "Report when lateral deviation exceeds", 11: "Reporting interval", 12: "Flight ID", 13: "Predicted route",
	14: "Earth reference data", 15: "Air reference data", 16: "Meteo data", 17: "Airframe ID",
	18: "Report when vertical speed is", 19: "Report when altitude out of range", 20: "Report waypoint changes",
	21: "Aircraft intent data",
}

// ParseADSCUplink decodes an ADS-C uplink payload (CRC removed).
func ParseADSCUplink(payload []byte) ADSC {
	var a ADSC
	b := payload
	for len(b) > 0 {
		tag := int(b[0])
		name, ok := adscUplinkNames[tag]
		if !ok {
			a.Err = fmt.Sprintf("unknown tag %d", tag)
			return a
		}
		b = b[1:]
		var data any
		switch tag {
		case 2, 6:
			if len(b) < 1 {
				a.Err = fmt.Sprintf("tag %d: %v", tag, errShort)
				return a
			}
			data, b = ADSCContractNum{int(b[0])}, b[1:]
		case 7, 8, 9:
			c, rest, err := parseADSCContract(b)
			if err != nil {
				a.Err = fmt.Sprintf("tag %d: %v", tag, err)
				return a
			}
			data, b = c, rest
		}
		a.Tags = append(a.Tags, ADSCTag{Tag: tag, Name: name, Data: data})
	}
	return a
}

// parseADSCContract reads a contract number and the request groups after it, up to a tag that is not a request
// group (the next request of the same message).
func parseADSCContract(b []byte) (ADSCContract, []byte, error) {
	if len(b) < 1 {
		return ADSCContract{}, b, errShort
	}
	c := ADSCContract{Contract: int(b[0])}
	b = b[1:]
	for len(b) > 0 {
		tag := int(b[0])
		name, ok := adscRequestNames[tag]
		if !ok {
			break
		}
		b = b[1:]
		size := 1
		switch tag {
		case 19:
			size = 4
		case 21:
			size = 2
		case 20:
			size = 0
		}
		if len(b) < size {
			return c, b, fmt.Errorf("group %d: %w", tag, errShort)
		}
		var data any
		switch tag {
		case 10:
			data = ADSCLateralDeviation{float64(b[0]) / 8}
		case 11:
			// scaling factor 0, 1, 8 or 64 (the two top bits), times the rate plus one
			sf := [4]int{0, 1, 8, 64}[b[0]>>6]
			data = ADSCInterval{sf * (int(b[0]&0x3F) + 1)}
		case 12, 13, 14, 15, 16, 17:
			data = ADSCModulus{int(b[0])}
		case 18:
			data = ADSCVerticalSpeed{int(int8(b[0])) * 64}
		case 19:
			data = ADSCAltitudeRange{CeilingFt: int(int16(uint16(b[0])<<8|uint16(b[1]))) * 4, FloorFt: int(int16(uint16(b[2])<<8|uint16(b[3]))) * 4}
		case 21:
			data = ADSCIntent{Modulus: int(b[0]), ProjectionMin: int(b[1])}
		}
		c.Groups = append(c.Groups, ADSCTag{Tag: tag, Name: name, Data: data})
		b = b[size:]
	}
	return c, b, nil
}
