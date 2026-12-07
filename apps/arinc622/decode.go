package arinc622

// Result is a decoded ARINC 622 message: the envelope plus the decoded content
// that matches its IMI (at most one of CPDLC, ADSC and AFN is set).
type Result struct {
	Envelope
	CPDLC *CPDLC
	ADSC  *ADSC
	AFN   *AFN
	// DisconnectReason is set for an ADS-C DIS message.
	DisconnectReason string
}

// Decode reads a message text as ARINC 622. uplink tells the direction of the
// message (CPDLC uses a different message set each way). The second result is
// false when the text is not ARINC 622. A message whose CRC failed is still
// returned, with CRCOK false and nothing decoded from the payload.
func Decode(text string, uplink bool) (Result, bool) {
	env, ok := ParseEnvelope(text)
	if !ok {
		return Result{}, false
	}
	res := Result{Envelope: env}
	if env.IMI == IMIAFN {
		if env.CRCOK {
			a := ParseAFN(env.Text)
			res.AFN = &a
		}
		return res, true
	}
	if !env.CRCOK {
		return res, true
	}
	switch env.IMI {
	case IMIAT1, IMICR1, IMICC1, IMIDR1:
		c := ParseCPDLC(env.Payload, uplink)
		res.CPDLC = &c
	case IMIADS:
		a := ParseADSC(env.Payload)
		if uplink {
			a = ParseADSCUplink(env.Payload)
		}
		res.ADSC = &a
	case IMIDIS:
		if _, t, err := ParseADSCDisconnect(env.Payload); err == nil {
			res.DisconnectReason = t
		}
	}
	return res, true
}
