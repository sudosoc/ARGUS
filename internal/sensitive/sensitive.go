// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package sensitive keeps the analysis away from protected personal characteristics.
//
// ARGUS never draws conclusions about a person's religion or belief, health, sexual orientation
// or gender identity, or political and trade-union affiliation, even when such words appear in
// the evidence: it records what was found, but it does not derive a persona, interests, skills,
// associates, links or a timeline from them, and it never reports them as insights. There is no
// setting to switch this off.
//
// The check is a deliberate, transparent word list (English and Arabic, with common stems), not
// a model. It errs towards withholding: a harmless text that happens to use one of the words is
// left out of the derived views (the evidence itself is untouched). It cannot catch every way of
// saying these things, so it lowers the risk but is not a guarantee.
package sensitive

import (
	"reflect"
	"strings"
	"sync"
	"unicode"
)

// Categories are the protected areas, in the words used in the interface and the documentation.
var Categories = []string{"religion or belief", "health", "sexual orientation or gender identity", "political or trade-union affiliation"}

type rule struct {
	cat     int
	words   []string // exact words
	stems   []string // word prefixes (at least four letters)
	phrases []string // multi-word phrases
}

var rules = []rule{
	{cat: 0,
		words: []string{"god", "allah", "jesus", "christ", "bible", "quran", "koran", "torah", "church", "mosque", "synagogue", "imam", "rabbi", "pastor", "priest", "hijab", "niqab", "kippah", "halal", "kosher", "ramadan", "easter", "eid", "diwali", "sunni", "shia", "shi'a", "shiite", "jew", "churches", "hijabi", "copt", "coptic", "wiccan", "pagan", "agnostic", "atheist", "atheism", "humanist",
			"الله", "ربنا", "يسوع", "المسيح", "انجيل", "قران", "تورات", "كنيسه", "مسجد", "كنيس", "قس", "قسيس", "راهب", "حجاب", "نقاب", "رمضان", "سني", "شيعي", "قبطي", "ملحد", "الحاد", "اسلام", "اسلامي", "مسلم", "مسلمه", "مسيحي", "مسيحيه", "يهودي", "سلفي", "صوفي", "ازهري", "مساجد", "كنائس", "كنايس", "يهود", "شيعه"},
		stems:   []string{"pray", "christian", "muslim", "islam", "jewish", "judais", "hindu", "buddhis", "sikh", "catholic", "protestant", "evangelic", "orthodox", "mormon", "pentecost", "jehovah", "theolog", "sermon", "religio", "spiritual", "worship", "scriptur", "scientolog", "baptis", "methodis", "lutheran", "anglican", "salafi", "sufi", "ahmadi", "bahai", "zoroastr", "taoist", "shinto"},
		phrases: []string{"born again", "bar mitzvah", "praise the lord", "inshallah", "alhamdulillah", "mashallah", "subhanallah", "god bless", "في سبيل الله", "ان شاء الله", "الحمد لله", "ما شاء الله"}},
	{cat: 1,
		words: []string{"hiv", "ptsd", "adhd", "ocd", "cancer", "tumor", "tumour", "diabetic", "diabetes", "depressed", "depression", "anxiety", "bipolar", "schizophrenia", "autistic", "autism", "dyslexia", "dyslexic", "epilepsy", "epileptic", "asthma", "arthritis", "migraine", "alzheimer", "alzheimers", "dementia", "disabled", "disability", "handicapped", "illness", "disease", "chronic", "chemo", "chemotherapy", "pregnant", "pregnancy", "miscarriage", "infertility", "ivf", "anorexia", "bulimia", "addiction", "addict", "rehab", "paralysed", "paralyzed", "wheelchair", "terminally", "diagnosed", "diagnosis",
			"سرطان", "ورم", "سكري", "اكتئاب", "توحد", "صرع", "ايدز", "اعاقه", "معاق", "مريض", "مرض", "مرضي", "امراض", "ادمان", "مدمن", "شلل", "الزهايمر", "ربو", "جلطه", "تشخيص"},
		stems:   []string{"cancer", "diabet", "depress", "schizo", "autis", "epilep", "alzheim", "disabilit", "mentally", "psychiatr", "disorder", "syndrome", "leukem", "leukaem", "lymphom", "carcinom", "sclerosis", "parkinson", "tourette", "transplant", "dialysis", "amputee"},
		phrases: []string{"mental health", "medical condition", "health condition", "health issue", "health issues", "living with hiv", "living with cancer", "living with depression", "living with diabetes", "living with ptsd", "living with a disability", "living with disability", "living with illness", "living with a chronic", "chronic pain", "eating disorder", "panic attack", "suicidal", "self harm", "self-harm", "sober since", "صحه نفسيه", "حاله صحيه", "امراض مزمنه", "كرسي متحرك", "انا حامل", "حامل في الشهر", "حامل بطفل"}},
	{cat: 2,
		words: []string{"gay", "gays", "lesbian", "lesbians", "bisexual", "pansexual", "asexual", "queer", "lgbt", "lgbtq", "lgbtqia", "transgender", "transsexual", "nonbinary", "non-binary", "genderqueer", "genderfluid", "intersex", "homosexual", "homosexuality", "heterosexual", "closeted", "pronouns",
			"مثلي", "مثليه", "مثليين", "شذوذ"},
		stems:   []string{"lgbt", "homosex", "bisex", "transgend", "transsex", "genderqueer", "genderfluid", "heterosex", "drag queen"},
		phrases: []string{"sexual orientation", "gender identity", "coming out", "came out as", "trans woman", "trans women", "trans man", "trans men", "trans rights", "trans people", "متحول جنسيا", "متحوله جنسيا", "drag queen", "drag king", "he/him", "she/her", "they/them", "ميول جنسيه", "هويه جنسيه", "الهويه الجنسيه", "تحول جنسي", "ميول جنسيه"}},
	{cat: 3,
		words: []string{"democrat", "democrats", "republican", "republicans", "conservative", "conservatives", "liberal", "liberals", "liberalism", "conservatism", "leftist", "rightist", "socialist", "communist", "marxist", "leninist", "maoist", "fascist", "nazi", "nationalist", "populist", "anarchist", "libertarian", "maga", "tory", "tories", "gop", "brexit", "activist", "activism", "protest", "protesting", "protester", "protestor", "campaigner", "unionist", "unionised", "unionized", "politics", "political", "politician", "senator", "parliament",
			"حزب", "احزاب", "حزبي", "سياسه", "سياسي", "سياسيه", "انتخابات", "برلمان", "ليبرالي", "علماني", "يساري", "يميني", "اشتراكي", "شيوعي", "ناصري", "اخوان", "اخواني", "ثوري", "ثوره", "ثوار", "ناشط", "نشطاء", "معارض", "معارضه", "نقابه", "نقابي"},
		stems:   []string{"democrat", "republican", "conservativ", "socialis", "communis", "marxis", "fascis", "nationalis", "populis", "anarchis", "libertarian", "activis", "political", "politics", "trade-union", "tradeunion", "labour-", "partisan", "ideolog"},
		phrases: []string{"labour party", "green party", "tory party", "trade union", "trade-union", "labor union", "labour union", "union member", "union rep", "shop steward", "left wing", "left-wing", "right wing", "right-wing", "far left", "far right", "far-right", "far-left", "vote for", "voted for", "campaign for", "مرشح للانتخابات", "مرشح لمجلس", "مرشح حزب", "مرشح رئاسي", "مرشح برلماني", "حزب الله", "نقابه العمال", "الاخوان المسلمين", "اليمين المتطرف", "اقصى اليسار"}},
}

var arabicFold = strings.NewReplacer("أ", "ا", "إ", "ا", "آ", "ا", "ٱ", "ا", "ى", "ي", "ة", "ه", "ؤ", "و", "ئ", "ي", "ـ", "")

// normalise lowercases, folds Arabic letter variants and strips diacritics, and returns the text as
// space-separated words (letters, digits and the two joiners "-" and "/" inside a word are kept).
func normalise(s string) []string {
	s = arabicFold.Replace(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '/' || r == '\'':
			b.WriteRune(r)
		case unicode.Is(unicode.Mn, r): // combining marks, including Arabic diacritics
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Fields(b.String())
}

// stripAl removes the Arabic definite article, the common one-letter prefixes and the plural/feminine endings so
// "المسجد", "بالمسجد" and "المسلمين" meet "مسجد" and "مسلم".
func stripAl(w string) []string {
	out := []string{w}
	var bases []string
	for _, p := range []string{"ال", "وال", "بال", "لل", "ولل", "وبال", "فال", "كال"} {
		if strings.HasPrefix(w, p) && len([]rune(w)) > len([]rune(p))+1 {
			bases = append(bases, strings.TrimPrefix(w, p))
		}
	}
	if r := []rune(w); len(r) > 3 && (r[0] == 'و' || ((r[0] == 'ب' || r[0] == 'ل' || r[0] == 'ف') && len(r) > 4)) {
		bases = append(bases, string(r[1:]))
	}
	out = append(out, bases...)
	for _, b := range append([]string{w}, bases...) {
		r := []rune(b)
		if len(r) < 5 {
			continue
		}
		for _, suf := range []string{"ات", "ون", "ين", "يه", "ه"} {
			if strings.HasSuffix(b, suf) {
				out = append(out, strings.TrimSuffix(b, suf))
			}
		}
	}
	return out
}

// bare drops a leading Arabic article so a phrase such as "الصحة النفسية" meets the rule "صحة نفسية".
func bare(w string) string {
	for _, p := range []string{"وبال", "ولل", "وال", "بال", "فال", "كال", "لل", "ال"} {
		if strings.HasPrefix(w, p) && len([]rune(w)) > len([]rune(p))+1 {
			return strings.TrimPrefix(w, p)
		}
	}
	return w
}

// harmlessWords are places, names and companies that only start like a protected word (Islamabad, Activision).
var harmlessWords = []string{"islamabad", "christiansand", "christiansen", "christianson", "christiania", "prayagraj", "baptista", "baptiste", "hindustan", "activision"}

func harmless(w string) bool {
	for _, h := range harmlessWords {
		if strings.HasPrefix(w, h) {
			return true
		}
	}
	return false
}

// Match reports which protected categories the text touches (empty if none).
func Match(text string) []string {
	if len(text) < 2 {
		return nil
	}
	words := normalise(text)
	if len(words) == 0 {
		return nil
	}
	// "liberal arts" is a field of study, not a political position.
	joined := " " + strings.Join(words, " ") + " "
	joined = strings.ReplaceAll(joined, " liberal arts ", " ")
	words = strings.Fields(joined)
	var bareWords []string
	var forms []string
	for _, w := range words {
		bareWords = append(bareWords, bare(w))
		if harmless(w) {
			continue
		}
		forms = append(forms, stripAl(w)...)
		if strings.ContainsAny(w, "/-'") { // r/atheism, anti-war, don't: look at the parts as well
			for _, part := range strings.FieldsFunc(w, func(r rune) bool { return r == '/' || r == '-' || r == '\'' }) {
				if !harmless(part) {
					forms = append(forms, stripAl(part)...)
				}
			}
		}
	}
	joinedBare := " " + strings.Join(bareWords, " ") + " "
	var cats []string
	comp := compiled()
	for ri, r := range rules {
		hit := false
		for _, f := range forms {
			if comp[ri].word(f) || hitStem(r, f) {
				hit = true
				break
			}
		}
		if !hit {
			for _, ph := range comp[ri].phrases {
				if strings.Contains(joined, ph) || strings.Contains(joinedBare, ph) {
					hit = true
					break
				}
			}
		}
		if hit {
			cats = append(cats, Categories[r.cat])
		}
	}
	return cats
}

// compiledRule is a rule prepared once: exact words as a set and phrases already normalised (and padded with spaces).
type compiledRule struct {
	set     map[string]bool
	phrases []string
}

func (c compiledRule) word(w string) bool {
	if c.set[w] {
		return true
	}
	return strings.HasSuffix(w, "s") && c.set[w[:len(w)-1]]
}

var (
	compileOnce   sync.Once
	compiledRules []compiledRule
)

func compiled() []compiledRule {
	compileOnce.Do(func() {
		for _, r := range rules {
			c := compiledRule{set: make(map[string]bool, len(r.words))}
			for _, x := range r.words {
				c.set[x] = true
			}
			for _, p := range r.phrases {
				c.phrases = append(c.phrases, " "+strings.Join(normalise(p), " ")+" ")
			}
			compiledRules = append(compiledRules, c)
		}
	})
	return compiledRules
}

// hitWord is the reference (uncompiled) word test, kept for the differential test.
func hitWord(r rule, w string) bool {
	for _, x := range r.words {
		if w == x || w == x+"s" {
			return true
		}
	}
	return hitStem(r, w)
}

func hitStem(r rule, w string) bool {
	for _, p := range r.stems {
		if len(w) >= len(p) && strings.HasPrefix(w, p) {
			return true
		}
	}
	return false
}

// Is reports whether the text touches a protected category.
func Is(text string) bool { return len(Match(text)) > 0 }

// Keep returns the items that do not touch a protected category and how many were left out.
func Keep(items []string) (kept []string, withheld int) {
	for _, s := range items {
		if Is(s) {
			withheld++
			continue
		}
		kept = append(kept, s)
	}
	return kept, withheld
}

// Withheld is the placeholder written where a derived string had to be removed.
const Withheld = "[withheld]"

// Scrub walks v (a pointer to a struct, slice or map of derived output) and replaces every string that
// touches a protected category with Withheld. It returns how many strings it replaced. It is the last
// line of defence behind the targeted filters in each analysis, so a new analysis cannot leak by accident.
//
// allow lists the person's own names, handles and addresses: they are taken out of a text before it is judged
// (a person called "Islam Ahmed" is not a statement about religion), but the text around them is still judged.
func Scrub(v any, allow ...string) int {
	n := 0
	scrub(reflect.ValueOf(v), &n, allowed(allow))
	return n
}

func allowed(in []string) []string {
	var out []string
	for _, a := range in {
		if a = strings.ToLower(strings.TrimSpace(a)); len([]rune(a)) >= 3 {
			out = append(out, a)
		}
	}
	return out
}

// isExcept is Is with the allowed own names removed first.
func isExcept(s string, allow []string) bool {
	if !Is(s) {
		return false
	}
	if len(allow) == 0 {
		return true
	}
	l := strings.ToLower(s)
	for _, a := range allow {
		l = strings.ReplaceAll(l, a, " ")
	}
	return Is(l)
}

func scrub(v reflect.Value, n *int, allow []string) {
	switch v.Kind() {
	case reflect.Ptr:
		if !v.IsNil() {
			scrub(v.Elem(), n, allow)
		}
	case reflect.Interface:
		if !v.IsNil() && v.CanSet() {
			c := reflect.New(v.Elem().Type()).Elem() // the held value is not addressable: scrub a copy and store it back
			c.Set(v.Elem())
			scrub(c, n, allow)
			v.Set(c)
		} else if !v.IsNil() {
			scrub(v.Elem(), n, allow)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				scrub(v.Field(i), n, allow)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			scrub(v.Index(i), n, allow)
		}
	case reflect.Map:
		for _, k2 := range v.MapKeys() {
			e := v.MapIndex(k2)
			if e.Kind() == reflect.String && isExcept(e.String(), allow) {
				v.SetMapIndex(k2, reflect.ValueOf(Withheld).Convert(e.Type()))
				*n++
			} else if k := e.Kind(); k == reflect.Ptr || k == reflect.Struct || k == reflect.Slice || k == reflect.Interface || k == reflect.Map || k == reflect.Array {
				c := reflect.New(e.Type()).Elem()
				c.Set(e)
				scrub(c, n, allow)
				v.SetMapIndex(k2, c)
			}
		}
	case reflect.String:
		if v.CanSet() && v.String() != Withheld && isExcept(v.String(), allow) {
			v.SetString(Withheld)
			*n++
		}
	}
}

// tagRoots are distinctive roots that mark a joined hashtag, handle or host (#proudmuslim) as protected.
var tagRoots = []string{"muslim", "islam", "christian", "catholic", "jewish", "atheis", "mentalhealth", "lgbt", "transgender", "lesbian", "bisexual", "socialist", "socialism"}
var tagPrefixes = []string{"gaypride", "gayrights", "translives", "transrights"}

// IsTag is Is for the places where words arrive glued together: hashtags (collectors lower-case them), handles and
// hosts. Besides what Is finds it checks the roots of protected words inside one token, a rule phrase written without
// its spaces, and the hosts of dating and similar sites.
func IsTag(s string) bool {
	if Is(s) {
		return true
	}
	t := strings.ToLower(strings.TrimSpace(s))
	if strings.Contains(t, ".") && !strings.ContainsAny(t, " /") && SiteKind(t) != "" && SiteKind(t) != "adult" {
		return true
	}
	t = tagStrip.Replace(t)
	if t == "" || harmless(t) {
		return false
	}
	if t == "trans" {
		return true
	}
	for _, r := range tagRoots {
		if strings.Contains(t, r) {
			return true
		}
	}
	for _, p := range tagPrefixes {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	for _, r := range rules {
		for _, p := range r.phrases {
			if q := strings.Join(normalise(p), ""); len(q) >= 6 && t == q {
				return true
			}
		}
	}
	return false
}

var tagStrip = strings.NewReplacer("#", "", "@", "", "_", "", "-", "", ".", "", " ", "")
