package cellar

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Common bottle sizes in millilitres.
const (
	Piccolo    = 187
	Half       = 375
	Standard   = 750
	Litre      = 1000
	Magnum     = 1500
	Jeroboam   = 3000 // Champagne/Burgundy; a Bordeaux "double magnum"
	Rehoboam   = 4500
	Imperial   = 6000 // Bordeaux; Methuselah in Champagne
	Salmanazar = 9000
)

var namedSizes = map[string]int{
	"piccolo": Piccolo, "split": Piccolo, "quarter": Piccolo,
	"half": Half, "halfbottle": Half, "demi": Half,
	"standard": Standard, "bottle": Standard,
	"litre": Litre, "liter": Litre,
	"magnum":       Magnum,
	"doublemagnum": Jeroboam, "jeroboam": Jeroboam,
	"rehoboam": Rehoboam,
	"imperial": Imperial, "methuselah": Imperial, "methusaleh": Imperial,
	"salmanazar": Salmanazar,
}

// ParseSize converts a bottle size to millilitres. It accepts what the wine
// apps write: "750ml", "750mL", "750 ml", "75cl", "1.5L", "1,5 l", "0.75",
// "Magnum", "MAGNUM 1.5L", or a bare number. A bare number under 20 is read as
// litres, otherwise as millilitres, the same rule InVintory's importer uses.
func ParseSize(s string) (int, error) {
	orig := s
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0, fmt.Errorf("decant: empty bottle size")
	}
	if ml, ok := namedSizes[normaliseWord(s)]; ok {
		return ml, nil
	}
	// "MAGNUM 1.5L": trust the number, ignore the name.
	fields := strings.Fields(s)
	if len(fields) > 1 {
		if _, ok := namedSizes[normaliseWord(fields[0])]; ok {
			s = strings.Join(fields[1:], "")
		}
	}
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, ",", ".")
	unit := 0.0
	switch {
	case strings.HasSuffix(s, "ml"):
		unit, s = 1, strings.TrimSuffix(s, "ml")
	case strings.HasSuffix(s, "cl"):
		unit, s = 10, strings.TrimSuffix(s, "cl")
	case strings.HasSuffix(s, "l"):
		unit, s = 1000, strings.TrimSuffix(s, "l")
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 || math.IsInf(n, 0) {
		return 0, fmt.Errorf("decant: invalid bottle size %q", orig)
	}
	if unit == 0 {
		unit = 1
		if n < 20 {
			unit = 1000
		}
	}
	ml := int(math.Round(n * unit))
	if ml <= 0 {
		return 0, fmt.Errorf("decant: invalid bottle size %q", orig)
	}
	return ml, nil
}
