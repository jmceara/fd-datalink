package output

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// sink delivers one rendered message. send may block briefly; an error makes the router reconnect with
// back-off. close frees what the sink holds.
type sink interface {
	send(line []byte, at time.Time) error
	close()
}

// ---- UDP (also airframes.io) ----

type udpSink struct {
	addr string
	conn net.Conn
}

func newUDP(addr string) (sink, error) {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return nil, fmt.Errorf("udp address %q: %w", addr, err)
	}
	return &udpSink{addr: addr}, nil
}

func (u *udpSink) send(line []byte, _ time.Time) error {
	if u.conn == nil {
		c, err := net.DialTimeout("udp", u.addr, 5*time.Second)
		if err != nil {
			return err
		}
		u.conn = c
	}
	_ = u.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := u.conn.Write(append(line, '\n')); err != nil {
		u.conn.Close()
		u.conn = nil
		return err
	}
	return nil
}

func (u *udpSink) close() {
	if u.conn != nil {
		u.conn.Close()
	}
}

// ---- TCP: a connection to a listening program (one line per message) ----

type tcpSink struct {
	addr string
	conn net.Conn
}

func newTCP(addr string) (sink, error) {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return nil, fmt.Errorf("tcp address %q: %w", addr, err)
	}
	return &tcpSink{addr: addr}, nil
}

func (t *tcpSink) send(line []byte, _ time.Time) error {
	if t.conn == nil {
		c, err := net.DialTimeout("tcp", t.addr, 5*time.Second)
		if err != nil {
			return err
		}
		t.conn = c
	}
	_ = t.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := t.conn.Write(append(line, '\n')); err != nil {
		t.conn.Close()
		t.conn = nil
		return err
	}
	return nil
}

func (t *tcpSink) close() {
	if t.conn != nil {
		t.conn.Close()
	}
}

// ---- file: one file per day (or per hour), named by the UTC time ----

type fileSink struct {
	dir      string
	keepDays int
	hourly   bool
	ext      string
	f        *os.File
	period   string
	pruned   string
}

func newFile(dir string, keepDays int, hourly bool, ext string) (sink, error) {
	if dir == "" {
		return nil, errors.New("file output needs a directory")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	if ext == "" {
		ext = ".jsonl"
	}
	return &fileSink{dir: dir, keepDays: keepDays, hourly: hourly, ext: ext}, nil
}

const (
	fileDay  = "2006-01-02"
	fileHour = "2006-01-02-15"
)

func (s *fileSink) send(line []byte, at time.Time) error {
	layout := fileDay
	if s.hourly {
		layout = fileHour
	}
	period := at.UTC().Format(layout)
	if s.f == nil || period != s.period {
		if s.f != nil {
			s.f.Close()
			s.f = nil
		}
		f, err := os.OpenFile(filepath.Join(s.dir, "datalink-"+period+s.ext), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			return err
		}
		s.f, s.period = f, period
		s.prune(at)
	}
	_, err := s.f.Write(append(line, '\n'))
	return err
}

// prune deletes the files of this output (its extension, daily or hourly) older than keepDays, once per day.
func (s *fileSink) prune(now time.Time) {
	day := now.UTC().Format(fileDay)
	if s.keepDays <= 0 || s.pruned == day {
		return
	}
	s.pruned = day
	entries, _ := os.ReadDir(s.dir)
	cut := now.UTC().AddDate(0, 0, -s.keepDays).Format(fileDay)
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, "datalink-") || !strings.HasSuffix(n, s.ext) {
			continue
		}
		d := strings.TrimSuffix(strings.TrimPrefix(n, "datalink-"), s.ext)
		if len(d) != len(fileDay) && len(d) != len(fileHour) {
			continue
		}
		if _, err := time.Parse(fileDay, d[:len(fileDay)]); err == nil && d[:len(fileDay)] < cut {
			_ = os.Remove(filepath.Join(s.dir, n))
		}
	}
}

func (s *fileSink) close() {
	if s.f != nil {
		s.f.Close()
	}
}

// ---- external program: JSON lines on its standard input ----

type programSink struct {
	argv []string
	cmd  *exec.Cmd
	in   io.WriteCloser
	mu   sync.Mutex
}

func newProgram(command string) (sink, error) {
	argv := strings.Fields(command)
	if len(argv) == 0 {
		return nil, errors.New("program output needs a command")
	}
	return &programSink{argv: argv}, nil
}

func (p *programSink) send(line []byte, _ time.Time) error {
	if p.cmd == nil {
		cmd := exec.Command(p.argv[0], p.argv[1:]...) // no shell: the words are the arguments
		in, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		p.cmd, p.in = cmd, in
		go func() { _ = cmd.Wait() }()
	}
	if _, err := p.in.Write(append(line, '\n')); err != nil {
		p.close()
		return err
	}
	return nil
}

func (p *programSink) close() {
	if p.cmd != nil {
		p.in.Close()
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		p.cmd = nil
	}
}

// ---- MQTT 3.1.1, QoS 0 publish only ----

type mqttSink struct {
	addr, topic, user, pass string
	useTLS                  bool
	conn                    net.Conn
}

func newMQTT(addr, topic, user, pass string) (sink, error) {
	s := &mqttSink{topic: topic, user: user, pass: pass}
	switch {
	case strings.HasPrefix(addr, "ssl://"), strings.HasPrefix(addr, "tls://"), strings.HasPrefix(addr, "mqtts://"):
		s.useTLS = true
		addr = addr[strings.Index(addr, "://")+3:]
	case strings.HasPrefix(addr, "tcp://"), strings.HasPrefix(addr, "mqtt://"):
		addr = addr[strings.Index(addr, "://")+3:]
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return nil, fmt.Errorf("mqtt address %q: %w", addr, err)
	}
	if topic == "" || strings.ContainsAny(topic, "+#\x00") {
		return nil, errors.New("mqtt needs a topic without wildcards")
	}
	s.addr = addr
	return s, nil
}

func mqttString(b []byte, s string) []byte {
	b = append(b, byte(len(s)>>8), byte(len(s)))
	return append(b, s...)
}

func mqttRemaining(n int) []byte {
	var out []byte
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		out = append(out, d)
		if n == 0 {
			return out
		}
	}
}

func (m *mqttSink) connect() error {
	d := net.Dialer{Timeout: 5 * time.Second}
	var c net.Conn
	var err error
	if m.useTLS {
		host, _, _ := net.SplitHostPort(m.addr)
		c, err = tls.DialWithDialer(&d, "tcp", m.addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	} else {
		c, err = d.Dial("tcp", m.addr)
	}
	if err != nil {
		return err
	}
	flags := byte(0x02) // clean session
	if m.user != "" {
		flags |= 0x80
		if m.pass != "" {
			flags |= 0x40
		}
	}
	vh := []byte{0, 4, 'M', 'Q', 'T', 'T', 4, flags, 0, 60}
	pl := mqttString(nil, fmt.Sprintf("fd-datalink-%d", time.Now().UnixNano()%1e9))
	if m.user != "" {
		pl = mqttString(pl, m.user)
		if m.pass != "" {
			pl = mqttString(pl, m.pass)
		}
	}
	pkt := append([]byte{0x10}, mqttRemaining(len(vh)+len(pl))...)
	pkt = append(append(pkt, vh...), pl...)
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write(pkt); err != nil {
		c.Close()
		return err
	}
	ack := make([]byte, 4)
	if _, err := io.ReadFull(bufio.NewReader(c), ack); err != nil {
		c.Close()
		return err
	}
	if ack[0] != 0x20 || ack[3] != 0 {
		c.Close()
		return fmt.Errorf("mqtt broker refused the connection (code %d)", ack[3])
	}
	m.conn = c
	return nil
}

func (m *mqttSink) send(line []byte, _ time.Time) error {
	if m.conn == nil {
		if err := m.connect(); err != nil {
			return err
		}
	}
	body := mqttString(nil, m.topic)
	body = append(body, line...)
	pkt := append([]byte{0x30}, mqttRemaining(len(body))...)
	pkt = append(pkt, body...)
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := m.conn.Write(pkt); err != nil {
		m.conn.Close()
		m.conn = nil
		return err
	}
	return nil
}

func (m *mqttSink) close() {
	if m.conn != nil {
		_, _ = m.conn.Write([]byte{0xE0, 0})
		m.conn.Close()
	}
}
