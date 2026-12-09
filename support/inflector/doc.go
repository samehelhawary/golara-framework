// Package inflector provides the English pluralizer and singularizer.
//
// Plural and Singular follow the source Pluralizer: counts of ±1, registered
// uncountable words and words that do not end in a letter or digit are left
// alone, and the result takes the case of the input. Pluralize and
// Singularize expose the raw rule engine (uninflected words, irregular
// substitutions, then ordered regular rules).
//
// The rule tables are compiled once, on first use. Results are memoised in a
// cache bounded to 1024 words per direction, so memory use does not grow with
// input.
package inflector
