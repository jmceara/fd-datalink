package miam

import (
	"fmt"
	"strings"
)

// File is the content of a file transfer frame (request, accept, segment, abort, pause, resume). The layout of each
// frame was read from libacars (MIT; see the package comment). Segments are not joined into the file: the segment
// that carries a CORE header shows it.
type File struct {
	// ID is the file identifier; All is set when a pause or resume names every file (identifier FFF).
	ID  int
	All bool
	// Size (bytes) and Until ("2026-12-07 12:00:00", UTC) come with a request.
	Size  int
	Until string
	// SegmentSize and the temporisations on the ground and in flight (seconds) come with an accept and a resume.
	SegmentSize           int
	GroundTempo, AirTempo int
	// Segment is the number of a file segment.
	Segment int
	// Reason (and ReasonText) say why a transfer was aborted.
	Reason     int
	ReasonText string
}

var abortReasons = []string{"File transfer request refused by receiver", "File segment out of context",
	"File transfer stopped by sender", "File transfer stopped by receiver", "File segment transmission failed"}

// digits reads n decimal digits at the start of s.
func digits(s string, n int) (int, bool) {
	if len(s) < n {
		return 0, false
	}
	v := 0
	for i := 0; i < n; i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	return v, true
}

// fileID reads a three-digit file identifier, or FFF (every file) when all is allowed.
func fileID(s string, all bool) (int, bool, bool) {
	if v, ok := digits(s, 3); ok {
		return v, false, true
	}
	if all && strings.HasPrefix(s, "FFF") {
		return 0xFFF, true, true
	}
	return 0, false, false
}

// parseFile reads the frame after its first character; the second result is false when the frame is malformed.
func parseFile(f Frame, s string) (File, *Core, bool) {
	body := strings.TrimRight(s, "\r\n")
	var x File
	var ok bool
	switch f {
	case FrameFileRequest: // file id (3), size (6), complete until YYMMDDhhmmss
		if len(body) != 21 {
			return x, nil, false
		}
		if x.ID, _, ok = fileID(body, false); !ok {
			return x, nil, false
		}
		if x.Size, ok = digits(body[3:], 6); !ok {
			return x, nil, false
		}
		t := body[9:]
		var v [6]int
		for i := range v {
			if v[i], ok = digits(t[2*i:], 2); !ok {
				return x, nil, false
			}
		}
		if v[1] < 1 || v[1] > 12 || v[2] > 31 || v[3] > 23 || v[4] > 59 || v[5] > 59 {
			return x, nil, false
		}
		x.Until = fmt.Sprintf("20%02d-%02d-%02d %02d:%02d:%02d", v[0], v[1], v[2], v[3], v[4], v[5])
	case FrameFileAccept: // file id (3), segment size (one hex digit), temporisations on ground and in flight (3 + 3)
		if len(body) != 10 {
			return x, nil, false
		}
		if x.ID, _, ok = fileID(body, false); !ok {
			return x, nil, false
		}
		switch c := body[3]; {
		case c >= '0' && c <= '9':
			x.SegmentSize = int(c - '0')
		case c >= 'A' && c <= 'F':
			x.SegmentSize = int(c-'A') + 10
		default:
			return x, nil, false
		}
		if x.GroundTempo, ok = digits(body[4:], 3); !ok {
			return x, nil, false
		}
		if x.AirTempo, ok = digits(body[7:], 3); !ok {
			return x, nil, false
		}
	case FrameFileSegment: // file id (3), segment id (3), the segment
		if x.ID, _, ok = fileID(s, false); !ok {
			return x, nil, false
		}
		if x.Segment, ok = digits(s[3:], 3); !ok {
			return x, nil, false
		}
		if c, ok := ParseCore(s[6:]); ok {
			return x, &c, true
		}
	case FrameFileAbort: // file id (3), reason (1)
		if len(body) != 4 {
			return x, nil, false
		}
		if x.ID, _, ok = fileID(body, false); !ok {
			return x, nil, false
		}
		if x.Reason, ok = digits(body[3:], 1); !ok {
			return x, nil, false
		}
		if x.Reason < len(abortReasons) {
			x.ReasonText = abortReasons[x.Reason]
		}
	case FrameXoff: // file id (3, or FFF)
		if len(body) != 3 {
			return x, nil, false
		}
		if x.ID, x.All, ok = fileID(body, true); !ok {
			return x, nil, false
		}
	case FrameXon: // file id (3, or FFF), temporisations on ground and in flight (3 + 3)
		if len(body) != 9 {
			return x, nil, false
		}
		if x.ID, x.All, ok = fileID(body, true); !ok {
			return x, nil, false
		}
		if x.GroundTempo, ok = digits(body[3:], 3); !ok {
			return x, nil, false
		}
		if x.AirTempo, ok = digits(body[6:], 3); !ok {
			return x, nil, false
		}
	default:
		return x, nil, false
	}
	return x, nil, true
}
