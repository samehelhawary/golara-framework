package inflector

import (
	"regexp"
	"strings"
	"unicode"
)

// transformation is one regular rule: when re matches the word, the word is
// rewritten with replace (Go regexp template syntax, e.g. "${1}ies").
type transformation struct {
	re      *regexp.Regexp
	replace string
	// notSuffix rejects a match when the lower-cased word ends with it. It
	// replaces the negative look-behind of the PHP source, which RE2 lacks.
	notSuffix string
}

func rule(pattern, replace string) transformation {
	return transformation{re: regexp.MustCompile("(?i)" + pattern), replace: replace}
}

// ruleset is one direction (plural or singular) of the English rules.
type ruleset struct {
	uninflected func(lower string) bool
	irregular   map[string]string
	regular     []transformation
}

// inflect applies the ruleset to word: uninflected words are returned as is,
// then irregular substitutions are tried, then the regular rules in order.
func (r *ruleset) inflect(word string) string {
	if word == "" {
		return word
	}

	lower := strings.ToLower(word)
	if r.uninflected(lower) {
		return word
	}

	if to, ok := r.irregular[lower]; ok {
		if lower[0] != word[0] {
			return strings.ToUpper(to[:1]) + to[1:]
		}

		return to
	}

	for i := range r.regular {
		t := &r.regular[i]
		if !t.re.MatchString(word) {
			continue
		}

		if t.notSuffix != "" && strings.HasSuffix(lower, t.notSuffix) {
			continue
		}

		return t.re.ReplaceAllString(word, t.replace)
	}

	return word
}

// uninflectedDefault lists words that are
// the same in singular and plural form, for both directions.
var uninflectedDefault = []string{
	`audio`, `bison`, `borghese`, `bream`, `breeches`, `britches`,
	`buffalo`, `butter`, `cantus`, `carp`, `cattle`, `chassis`, `clippers`,
	`clothing`, `coal`, `cod`, `coitus`, `compensation`, `congoese`,
	`contretemps`, `coreopsis`, `corps`, `cotton`, `data`, `debris`, `deer`,
	`diabetes`, `djinn`, `education`, `eland`, `elk`, `emoji`, `equipment`,
	`evidence`, `faroese`, `feedback`, `fish`, `flounder`, `flour`,
	`foochowese`, `food`, `furniture`, `gallows`, `genevese`, `genoese`,
	`gilbertese`, `gold`, `headquarters`, `herpes`, `hijinks`, `hottentotese`,
	`information`, `innings`, `jackanapes`, `jedi`, `kin`, `kiplingese`,
	`knowledge`, `kongoese`, `leather`, `love`, `lucchese`, `luggage`,
	`mackerel`, `maltese`, `management`, `metadata`, `mews`, `money`, `moose`,
	`mumps`, `music`, `nankingese`, `news`, `nexus`, `niasese`, `nutrition`,
	`offspring`, `oil`, `patience`, `pekingese`, `piedmontese`, `pincers`,
	`pistoiese`, `plankton`, `pliers`, `pokemon`, `police`, `polish`,
	`portuguese`, `proceedings`, `progress`, `rabies`, `rain`, `research`,
	`rhinoceros`, `rice`, `salmon`, `sand`, `sarawakese`, `scissors`,
	`series`, `shavese`, `shears`, `sheep`, `siemens`, `silk`,
	`sms`, `soap`, `social media`, `spam`, `species`, `staff`, `sugar`,
	`swine`, `talent`, `toothpaste`, `traffic`, `travel`, `trousers`, `trout`,
	`tuna`, `us`, `vermontese`, `vinegar`, `weather`, `wenchowese`, `wheat`,
	`whiting`, `wildebeest`, `wood`, `wool`, `yengeese`,
}

var uninflectedSingularExtra = []string{
	`clothes`, `data`, `fascia`, `fuchsia`, `galleria`, `mafia`,
	`militia`, `pants`, `petunia`, `sepia`, `trivia`, `utopia`,
}

var uninflectedPluralExtra = []string{
	`people`, `trivia`, `media`,
}

// irregularWords maps singular to plural for words no rule covers.
var irregularWords = map[string]string{
	"atlas":        "atlases",
	"axe":          "axes",
	"beef":         "beefs",
	"brother":      "brothers",
	"cafe":         "cafes",
	"chateau":      "chateaux",
	"niveau":       "niveaux",
	"child":        "children",
	"canvas":       "canvases",
	"cookie":       "cookies",
	"brownie":      "brownies",
	"corpus":       "corpuses",
	"cow":          "cows",
	"criterion":    "criteria",
	"curriculum":   "curricula",
	"demo":         "demos",
	"domino":       "dominoes",
	"echo":         "echoes",
	"epoch":        "epochs",
	"foot":         "feet",
	"fungus":       "fungi",
	"ganglion":     "ganglions",
	"gas":          "gases",
	"genie":        "genies",
	"genus":        "genera",
	"goose":        "geese",
	"graffito":     "graffiti",
	"hippopotamus": "hippopotami",
	"hoof":         "hoofs",
	"human":        "humans",
	"iris":         "irises",
	"larva":        "larvae",
	"leaf":         "leaves",
	"lens":         "lenses",
	"loaf":         "loaves",
	"man":          "men",
	"medium":       "media",
	"memorandum":   "memoranda",
	"mongoose":     "mongooses",
	"motto":        "mottoes",
	"move":         "moves",
	"mythos":       "mythoi",
	"niche":        "niches",
	"nucleus":      "nuclei",
	"numen":        "numina",
	"occiput":      "occiputs",
	"octopus":      "octopuses",
	"opus":         "opuses",
	"ox":           "oxen",
	"passerby":     "passersby",
	"penis":        "penises",
	"person":       "people",
	"plateau":      "plateaux",
	"runner-up":    "runners-up",
	"safe":         "safes",
	"sieve":        "sieves",
	"soliloquy":    "soliloquies",
	"son-in-law":   "sons-in-law",
	"syllabus":     "syllabi",
	"testis":       "testes",
	"thief":        "thieves",
	"tooth":        "teeth",
	"tornado":      "tornadoes",
	"trilby":       "trilbys",
	"turf":         "turfs",
	"valve":        "valves",
	"wave":         "waves",
	"zombie":       "zombies",
}

func pluralRules() []transformation {
	return []transformation{
		rule(`(s)tatus$`, `${1}tatuses`),
		rule(`(quiz)$`, `${1}zes`),
		rule(`^(ox)$`, `${1}en`),
		rule(`([m|l])ouse$`, `${1}ice`),
		rule(`(matr|vert|ind)(ix|ex)$`, `${1}ices`),
		rule(`(x|ch|ss|sh)$`, `${1}es`),
		rule(`([^aeiouy]|qu)y$`, `${1}ies`),
		rule(`(hive|gulf)$`, `${1}s`),
		rule(`(?:([^f])fe|([lr])f)$`, `${1}${2}ves`),
		rule(`sis$`, `ses`),
		rule(`([ti])um$`, `${1}a`),
		rule(`(tax)on$`, `${1}a`),
		rule(`(c)riterion$`, `${1}riteria`),
		rule(`(p)erson$`, `${1}eople`),
		rule(`(m)an$`, `${1}en`),
		rule(`(c)hild$`, `${1}hildren`),
		rule(`(f)oot$`, `${1}eet`),
		rule(`(buffal|her|potat|tomat|volcan)o$`, `${1}oes`),
		rule(`(alumn|bacill|cact|foc|fung|nucle|radi|stimul|syllab|termin|vir)us$`, `${1}i`),
		rule(`us$`, `uses`),
		rule(`(alias)$`, `${1}es`),
		rule(`(analys|ax|cris|test|thes)is$`, `${1}es`),
		rule(`s$`, `s`),
		rule(`^$`, ``),
		rule(`$`, `s`),
	}
}

func singularRules() []transformation {
	ia := rule(`([ti])a$`, `${1}um`)
	ia.notSuffix = "regatta"

	return []transformation{
		rule(`(s)tatuses$`, `${1}tatus`),
		rule(`(s)tatus$`, `${1}tatus`),
		rule(`(c)ampus$`, `${1}ampus`),
		rule(`^(.*)(menu)s$`, `${1}${2}`),
		rule(`(quiz)zes$`, `${1}`),
		rule(`(matr)ices$`, `${1}ix`),
		rule(`(vert|ind)ices$`, `${1}ex`),
		rule(`^(ox)en`, `${1}`),
		rule(`(alias)(es)*$`, `${1}`),
		rule(`(buffal|her|potat|tomat|volcan)oes$`, `${1}o`),
		rule(`(alumn|bacill|cact|foc|fung|nucle|radi|stimul|syllab|termin|viri?)i$`, `${1}us`),
		rule(`([ftw]ax)es`, `${1}`),
		rule(`(analys|ax|cris|test|thes)es$`, `${1}is`),
		rule(`(shoe|slave)s$`, `${1}`),
		rule(`(o)es$`, `${1}`),
		rule(`ouses$`, `ouse`),
		rule(`([^a])uses$`, `${1}us`),
		rule(`([m|l])ice$`, `${1}ouse`),
		rule(`(x|ch|ss|sh)es$`, `${1}`),
		rule(`(m)ovies$`, `${1}ovie`),
		rule(`(s)eries$`, `${1}eries`),
		rule(`([^aeiouy]|qu)ies$`, `${1}y`),
		rule(`([lr])ves$`, `${1}f`),
		rule(`(tive)s$`, `${1}`),
		rule(`(hive)s$`, `${1}`),
		rule(`(drive)s$`, `${1}`),
		rule(`(dive)s$`, `${1}`),
		rule(`(olive)s$`, `${1}`),
		rule(`([^fo])ves$`, `${1}fe`),
		rule(`(^analy)ses$`, `${1}sis`),
		rule(`((a)naly|(b)a|(d)iagno|(p)arenthe|(p)rogno|(s)ynop|(t)he)ses$`, `${1}${2}sis`),
		rule(`(tax)a$`, `${1}on`),
		rule(`(c)riteria$`, `${1}riterion`),
		ia,
		rule(`(p)eople$`, `${1}erson`),
		rule(`(m)en$`, `${1}an`),
		rule(`(c)hildren$`, `${1}hild`),
		rule(`(f)eet$`, `${1}oot`),
		rule(`(n)ews$`, `${1}ews`),
		rule(`eaus$`, `eau`),
		rule(`^tights$`, `tights`),
		rule(`^shorts$`, `shorts`),
		rule(`s$`, ``),
	}
}

// uninflectedMatcher builds the uninflected check. Plain words go into a set;
// the few true patterns of the source list are checked by hand, which keeps
// the hot path free of regular expressions.
func uninflectedMatcher(extra []string, plural bool) func(string) bool {
	set := make(map[string]struct{}, len(uninflectedDefault)+len(extra))

	for _, w := range uninflectedDefault {
		set[w] = struct{}{}
	}

	for _, w := range extra {
		set[w] = struct{}{}
	}

	return func(lower string) bool {
		if _, ok := set[lower]; ok {
			return true
		}

		// .*?media and sea[- ]bass
		if strings.HasSuffix(lower, "media") || lower == "sea-bass" || lower == "sea bass" {
			return true
		}

		if plural {
			// \w+ware
			stem, ok := strings.CutSuffix(lower, "ware")

			return ok && stem != "" && isWord(stem)
		}

		// .*ss
		return strings.HasSuffix(lower, "ss")
	}
}

func isWord(s string) bool {
	for _, r := range s {
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}

	return true
}

func newEnglish() (plural, singular *ruleset) {
	flipped := make(map[string]string, len(irregularWords))
	for from, to := range irregularWords {
		flipped[to] = from
	}

	plural = &ruleset{
		uninflected: uninflectedMatcher(uninflectedPluralExtra, true),
		irregular:   irregularWords,
		regular:     pluralRules(),
	}
	singular = &ruleset{
		uninflected: uninflectedMatcher(uninflectedSingularExtra, false),
		irregular:   flipped,
		regular:     singularRules(),
	}

	return plural, singular
}
