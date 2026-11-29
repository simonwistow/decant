package decant

// Readiness says whether a wine is ready to drink in a given year.
type Readiness string

const (
	// ReadinessUnknown: the wine has no drinking window.
	ReadinessUnknown Readiness = "unknown"
	// Hold: too young; the window hasn't opened.
	Hold Readiness = "hold"
	// Ready: inside the drinking window.
	Ready Readiness = "ready"
	// Peak: inside the peak window, which sits within the drinking window.
	Peak Readiness = "peak"
	// DrinkSoon: in the last year of the drinking window.
	DrinkSoon Readiness = "drink-soon"
	// PastPrime: the drinking window has closed.
	PastPrime Readiness = "past-prime"
)

// ReadinessIn reports where year falls in the window. A window with only
// one end is open on the other side. Peak, if given, takes precedence
// within the drinking window.
func ReadinessIn(window, peak *YearRange, year int) Readiness {
	if window == nil || (window.From == 0 && window.Until == 0) {
		if peak == nil {
			return ReadinessUnknown
		}
		window = peak
	}
	switch {
	case window.From != 0 && year < window.From:
		return Hold
	case window.Until != 0 && year > window.Until:
		return PastPrime
	case peak != nil && (peak.From == 0 || year >= peak.From) && (peak.Until == 0 || year <= peak.Until) && (peak.From != 0 || peak.Until != 0):
		return Peak
	case window.Until != 0 && year == window.Until:
		return DrinkSoon
	}
	return Ready
}

// Readiness reports whether w is ready to drink in year, using its own
// drinking and peak windows. Wines without a window are
// [ReadinessUnknown]; package estimate can supply a fallback.
func (w *Wine) Readiness(year int) Readiness {
	return ReadinessIn(w.DrinkWindow, w.PeakWindow, year)
}
