package ktory

import "strings"

type translationKey struct {
	item   int
	locale string
}

type reviewedTranslation struct {
	text, original, basis string
}

type translationReview struct {
	history           map[translationKey]map[string]string
	current, previous map[translationKey]reviewedTranslation
	counts            map[string]int
	version           uint64
}

func newTranslationReview() *translationReview {
	return &translationReview{
		history:  make(map[translationKey]map[string]string),
		current:  make(map[translationKey]reviewedTranslation),
		previous: make(map[translationKey]reviewedTranslation),
		counts:   make(map[string]int),
	}
}

func (e *Editor) refreshTranslationReview(restoring bool) {
	r := e.review
	if r == nil { // Temporary projections used for CSV import and export.
		return
	}
	r.version++
	r.previous, r.current = r.current, r.previous
	clear(r.counts)
	for id, item := range e.localized {
		for _, variant := range item.variants {
			if variant.text == "" || strings.EqualFold(variant.locale, item.originalLocale) {
				continue
			}
			key := translationKey{id, strings.ToLower(variant.locale)}
			previous := r.previous[key]
			basis := previous.basis
			if variant.text != previous.text {
				history := r.history[key]
				if history == nil {
					history = make(map[string]string)
					// Keep entire old script buffers out of session history.
					r.history[translationKey{key.item, strings.Clone(key.locale)}] = history
				}
				// Undo/redo revisits the basis of the restored wording. An
				// ordinary edit to previously used wording replaces its basis.
				var known bool
				if restoring {
					basis, known = history[variant.text]
				}
				if !known {
					basis = strings.Clone(item.original)
					history[strings.Clone(variant.text)] = basis
				}
			}
			r.current[key] = reviewedTranslation{variant.text, item.original, basis}
			if basis != item.original {
				r.counts[key.locale]++
			}
		}
	}
	clear(r.previous)
}

// StaleOriginal returns the original the current translation was written against.
func (e *Editor) StaleOriginal(item int, locale string) (string, bool) {
	key := translationKey{item, strings.ToLower(locale)}
	if e.review != nil {
		if current := e.review.current[key]; current.basis != current.original {
			return current.basis, true
		}
	}
	return "", false
}

// StaleLanguages lists this item's translations in their script order.
func (e *Editor) StaleLanguages(item int) []string {
	var languages []string
	for _, variant := range e.localized[item].variants {
		if _, stale := e.StaleOriginal(item, variant.locale); stale {
			languages = append(languages, variant.locale)
		}
	}
	return languages
}

func (e *Editor) StaleCount(locale string) int {
	return e.review.counts[strings.ToLower(locale)]
}

// NotNeeded acknowledges only the current wording of this translation.
func (e *Editor) NotNeeded(item int, locale string) {
	if _, stale := e.StaleOriginal(item, locale); !stale {
		return
	}
	key := translationKey{item, strings.ToLower(locale)}
	current := e.review.current[key]
	current.basis = strings.Clone(current.original)
	e.review.history[key][strings.Clone(current.text)] = current.basis
	e.review.current[key] = current
	e.review.counts[key.locale]--
	e.review.version++
}

// TranslationReviewVersion changes even when an acknowledgement leaves the source untouched.
func (e *Editor) TranslationReviewVersion() uint64 {
	return e.review.version
}
