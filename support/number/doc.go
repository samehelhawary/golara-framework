// Package number formats and parses numbers for people: grouped decimals,
// currency, percentages, file sizes, abbreviated and spelled-out numbers.
//
// Locale data (decimal and group separators, currency symbols and fraction
// digits) comes from golang.org/x/text and is resolved once per locale and
// cached, so formatting on the hot path is append-only with a single
// allocation for the returned string.
//
// Optional arguments are passed as [Option] values:
//
//	number.Format(100000.123, number.Precision(2))       // "100,000.12"
//	number.Currency(1, number.In("EUR"), number.Locale("de")) // "1,00 €"
//	number.FileSize(2048)                                // "2 KB"
//
// The process-wide default locale and currency ([UseLocale], [UseCurrency])
// mirror the source framework's static configuration. They are meant to be
// set once at boot; per-call [Locale] and [In] options are safe for
// concurrent use.
//
// Spelled-out numbers ([Spell], [SpellOrdinal]) and [Ordinal] are English
// only.
package number
