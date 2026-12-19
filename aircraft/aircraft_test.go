package aircraft

import (
	"database/sql"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"path/filepath"
	"testing"
)

// baseStation makes a small BaseStation.sqb with the columns real files have (and some they have that are not read).
func baseStation(t *testing.T) string {
	t.Helper()
	path := filepath.Join(testtmp.Dir(t), "BaseStation.sqb")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE Aircraft (AircraftID integer PRIMARY KEY, ModeS varchar(6) NOT NULL UNIQUE, ModeSCountry varchar(24),
			Registration varchar(20), Manufacturer varchar(60), ICAOTypeCode varchar(10), Type varchar(40), SerialNo varchar(30),
			RegisteredOwners varchar(100), OperatorFlagCode varchar(20), UserNotes varchar(300))`,
		`INSERT INTO Aircraft (ModeS, Registration, Manufacturer, ICAOTypeCode, Type, RegisteredOwners, OperatorFlagCode)
			VALUES ('E48C21', 'PR-XYZ', 'Airbus', 'A320', 'A320-214', 'Example Leasing', 'ABC')`,
		`INSERT INTO Aircraft (ModeS, Registration) VALUES ('a1b2c3', ' N123 ')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestBaseStationLookup(t *testing.T) {
	b, err := OpenBaseStation(baseStation(t))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	got, ok := b.Lookup("e48c21")
	want := Info{Registration: "PR-XYZ", TypeCode: "A320", Type: "A320-214", Manufacturer: "Airbus", Operator: "ABC", Owner: "Example Leasing"}
	if !ok || got != want {
		t.Fatalf("%+v %v", got, ok)
	}
	if got, ok := b.Lookup("A1B2C3"); !ok || got.Registration != "N123" || got.TypeCode != "" {
		t.Fatalf("lower-case ModeS, padded registration: %+v %v", got, ok)
	}
	for _, unknown := range []string{"000001", "", "E48C2", "E48C21X"} {
		if _, ok := b.Lookup(unknown); ok {
			t.Errorf("%q found", unknown)
		}
	}
	if _, ok := b.Lookup("e48c21"); !ok { // from the cache
		t.Fatal("cached answer lost")
	}
}

func TestBaseStationRefusesOtherFiles(t *testing.T) {
	if _, err := OpenBaseStation(filepath.Join(testtmp.Dir(t), "none.sqb")); err == nil {
		t.Fatal("a missing file opened")
	}
	path := filepath.Join(testtmp.Dir(t), "other.sqb")
	db, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	_, _ = db.Exec(`CREATE TABLE x (a int)`)
	db.Close()
	if _, err := OpenBaseStation(path); err == nil {
		t.Fatal("a database without the Aircraft table opened")
	}
	if err := os.WriteFile(path, []byte("not sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBaseStation(path); err == nil {
		t.Fatal("a text file opened")
	}
}
