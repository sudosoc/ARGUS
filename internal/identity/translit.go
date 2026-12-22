// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Name equivalence across spellings, scripts and nicknames.
//
// People are written many ways: Mohamed / Muhammad / Mohammed / محمد, Abdullah
// / Abd Allah / عبد الله, Bob / Robert. Exact word comparison misses all of
// them, which splits one person into several and breaks anchor matching. Each
// name word is therefore compared on three levels:
//
//	strong  identical, or listed as spellings of the same name (dictionary)
//	weak    same consonant skeleton (a transliteration-insensitive key), 3+ letters
//	none    otherwise
//
// The skeleton drops vowels and merges look-alike consonants (ث س ش ص → s,
// ت ط → t, ك ق → k, "kh" → x …), so the Arabic and Latin spellings of one
// name meet at the same key. Skeleton-only matches are *weak* on purpose:
// Hassan / Hussein / Hosni share one, and must not be merged on that alone.

// normalizeArabic removes diacritics and tatweel and unifies letter variants.
func normalizeArabic(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 0x064B && r <= 0x065F, r == 0x0670, r == 0x0640:
			continue
		case r == 'أ' || r == 'إ' || r == 'آ' || r == 'ٱ':
			b.WriteRune('ا')
		case r == 'ى' || r == 'ئ' || r == 'ی': // the last one is the Persian/Urdu keyboard's yeh
			b.WriteRune('ي')
		case r == 'ة':
			b.WriteRune('ه')
		case r == 'ک':
			b.WriteRune('ك')
		case r == 'ؤ':
			b.WriteRune('و')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isArabic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Arabic, r) {
			return true
		}
	}
	return false
}

var arabicSkeleton = map[rune]string{
	'ب': "b", 'ت': "t", 'ث': "s", 'ج': "g", 'ح': "h", 'خ': "x", 'د': "d", 'ذ': "z", 'ر': "r", 'ز': "z",
	'س': "s", 'ش': "s", 'ص': "s", 'ض': "d", 'ط': "t", 'ظ': "z", 'غ': "g", 'ف': "f", 'ق': "k", 'ك': "k",
	'ل': "l", 'م': "m", 'ن': "n", 'ه': "h", 'گ': "g", 'پ': "b",
	// ع ء و ي ا (and their forms) are vowels / glottal sounds: dropped
}

// skeleton reduces a name word to a script-independent consonant key. A doubled Latin letter counts once (Hassan), but two equal
// consonants with a vowel between them stay two (Khalil, خليل); Arabic does not write a doubled letter twice, so nothing is merged there.
func skeleton(w string) string {
	w = normalizeArabic(strings.ToLower(w))
	var b strings.Builder
	if isArabic(w) {
		for _, r := range bareWord(w) {
			b.WriteString(arabicSkeleton[r])
		}
		return b.String()
	}
	w = skeletonDigraphs.Replace(fold(w))
	var last rune
	for _, r := range w {
		switch r {
		case 'a', 'e', 'i', 'o', 'u', 'y', 'w', ' ':
			last = 0
			continue
		case 'j':
			r = 'g'
		case 'q', 'c':
			r = 'k'
		case 'v':
			r = 'f'
		case 'p':
			r = 'b'
		}
		if r != last {
			b.WriteRune(r)
			last = r
		}
	}
	return b.String()
}

// nameGroups lists spellings of the same given name or nickname. Arabic forms
// are written naturally and normalised at start-up.
var nameGroups = []string{
	// Arabic names
	"mohamed mohammed muhammad mohammad muhammed mohamad mohmed mahmed muhamed محمد",
	"ahmed ahmad ahmet احمد", "mahmoud mahmood mahmud محمود", "mostafa mustafa moustafa mustapha مصطفى",
	"ibrahim ebrahim ibraheem ابراهيم", "ismail ismael ismaeel isma3il اسماعيل", "youssef yusuf yousef yussef yusef يوسف",
	"omar umar omer عمر", "amr amro عمرو", "ali aly علي", "hassan hasan حسن", "hussein hussain hosein husain حسين",
	"hossam husam حسام", "khaled khalid خالد", "tarek tariq tareq طارق", "sherif sharif شريف", "osama usama اسامة",
	"karim kareem كريم", "abdullah abdallah abdulla abdalla عبدالله", "abdelrahman abdulrahman abdelrahmane abderrahman عبدالرحمن",
	"abdelaziz abdulaziz عبدالعزيز", "abdelhamid abdulhamid عبدالحميد", "abdelfattah abdulfattah عبدالفتاح",
	"mina mena مينا", "mariam maryam مريم", "fatma fatima fatimah فاطمة", "aisha aysha ayesha عائشة", "zeinab zainab zaynab زينب",
	"nour noor nur نور", "yasmin yasmine jasmine ياسمين", "sara sarah سارة", "hany hani هاني", "wael wail وائل",
	"waleed walid وليد", "samir sameer سمير", "samy sami سامي", "adel adil عادل", "essam isam عصام", "emad imad عماد",
	"ayman aiman ايمن", "hesham hisham هشام", "mazen mazin مازن", "ziad ziyad زياد", "bassem basem باسم", "hazem hazim حازم",
	"mamdouh mamdoh ممدوح", "magdy majdy majdi مجدي", "nabil نبيل", "rami ramy رامي", "salah salah صلاح", "salem salim سالم",
	"saad saad سعد", "yasser yasir ياسر", "mohsen mohsin محسن", "hamza حمزة", "bilal بلال", "anas انس", "ammar عمار", "malek malik مالك",
	"sayed sayyid sayed سيد", "gamal jamal جمال", "gaber jaber جابر", "gad jad جاد", "nader nadir نادر", "ashraf اشرف", "ehab ihab ايهاب",
	// English forms and nicknames
	"john johnny jonny", "robert bob rob bobby", "william bill will billy", "elizabeth liz beth betty", "michael mike mick",
	"james jim jimmy jamie", "david dave davy", "thomas tom tommy", "richard rick dick rich",
	"charles charlie chuck", "joseph joe joey", "daniel dan danny", "matthew matt", "christopher chris",
	"anthony tony", "andrew andy drew", "alexander alex", "katherine catherine kate katie kathy", "jennifer jen jenny",
	"margaret maggie meg peggy", "patricia pat patty tricia", "stephen steven steve", "nicholas nick", "samuel sam",
	"benjamin ben", "edward ed eddie ted", "jonathan jonathon", "timothy tim", "kenneth ken", "ronald ron", "donald don",
	"gregory greg", "peter pete", "geoffrey jeffrey jeff",
}

// A group that starts with "~" lists the forms of one name in different languages (John, Ivan, Juan). They are usually different
// people's names, so they only match weakly and are never searched for.
const translationMark = "~"

// groupsOf maps a spelling to every group that lists it: a word may be the short form of two names (Alex).
var groupsOf = map[string][]int{}

func init() {
	for i, g := range nameGroups {
		for _, f := range strings.Fields(strings.TrimPrefix(g, translationMark)) {
			key := foldWord(f)
			keys := []string{key}
			if b, ok := strings.CutPrefix(key, "ال"); ok && len([]rune(b)) >= 3 && !wholeWord[key] {
				keys = append(keys, b) // the article is dropped before names are compared
			}
			for _, k := range keys {
				if !slices.Contains(groupsOf[k], i+1) {
					groupsOf[k] = append(groupsOf[k], i+1)
				}
			}
		}
	}
}

// foldWord is the form name words are compared in.
func foldWord(w string) string {
	w = normalizeArabic(strings.ToLower(w))
	if !isArabic(w) {
		w = fold(w)
	}
	return w
}

func isTranslation(g int) bool { return strings.HasPrefix(nameGroups[g-1], translationMark) }

// groupID is the first group of spellings (never of translations) that lists a word, 0 when none does.
func groupID(w string) int {
	for _, g := range groupsOf[foldWord(w)] {
		if !isTranslation(g) {
			return g
		}
	}
	return 0
}

// groupLevel compares two folded words through the dictionary.
func groupLevel(a, b string) int {
	lvl := 0
	for _, g := range groupsOf[a] {
		if slices.Contains(groupsOf[b], g) {
			if !isTranslation(g) {
				return 2
			}
			lvl = 1
		}
	}
	return lvl
}

// forms lists the spellings a group holds, in the script asked for.
func forms(g int, arabic bool) []string {
	var out []string
	for _, f := range strings.Fields(nameGroups[g-1]) {
		if isArabic(f) == arabic {
			out = append(out, f)
		}
	}
	return out
}

// arabicName reports whether the dictionary knows the word as an Arabic name (it lists an Arabic form for it).
func arabicName(w string) bool {
	for _, g := range groupsOf[foldWord(w)] {
		if !isTranslation(g) && len(forms(g, true)) > 0 {
			return true
		}
	}
	return false
}

// tokenLevel compares two name words: 2 strong, 1 weak, 0 none.
func tokenLevel(a, b string) int {
	na, nb := foldWord(a), foldWord(b)
	if na == nb {
		return 2
	}
	lvl := groupLevel(na, nb)
	// a glued article is no part of the word: Elsayed = Alsayed = Sayed, whether or not a dictionary lists one of the forms
	ba, bb := bareWord(na), bareWord(nb)
	if len(ba) >= 4 && ba == bb {
		return 2
	}
	if lvl = max(lvl, groupLevel(ba, bb)); lvl > 0 {
		return lvl
	}
	// Only a key of three consonants or more says anything: with two, Joan, Jean and Juan are one name.
	if sa := skeleton(ba); len(sa) >= 3 && sa == skeleton(bb) {
		return 1
	}
	return 0
}

// wholeWord are names that merely begin with the letters of the article. The list cannot be complete; it holds the usual ones.
var wholeWord = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`الهام الياس الفت
		albert alberta alberti alberto albrecht albright alcala alcott alderman alderson aldous aldrich aldridge aldrin alejandra alejandro
		aleksander aleksandr aleksandra aleksei alessandra alessandro alessia alexander alexandra alexandre alexandria alexandru alexei alexis
		alfaro alfonso alford alfred alfredo algernon alicia alison alissa alisson alistair alastair alasdair aliyah allan allard allende alleyne
		allison allman allred almeida almodovar almond alonso alonzo alpert alston althea altman alvarado alvarez alvaro alward alyssa alanna alannah
		elaine elbert elbright eldridge eleanor elenor eleonora elfman elijah eliana elisabeth elisha elissa elizabeth elkind elkins elliman elliot
		elliott ellison ellsworth elmore elodie eloise elphick elspeth elston elsworth elvira elwood elyssa elham ellington elvington alton alden`) {
		m[normalizeArabic(w)] = true
	}
	return m
}()

// bareWord removes a glued article ("el", "al", "ال") from a folded name word when enough of a word remains.
func bareWord(w string) string {
	if wholeWord[w] {
		return w
	}
	if isArabic(w) {
		if b, ok := strings.CutPrefix(w, "ال"); ok && len([]rune(b)) >= 3 {
			return b
		}
		return w
	}
	for _, a := range []string{"el", "al"} {
		if rest, ok := strings.CutPrefix(w, a); ok && len(rest) >= 4 && (len(groupsOf[w]) == 0 || groupLevel(w, rest) == 2) {
			return rest
		}
	}
	return w
}

// compoundPrefix are words that belong to the next one ("Abd" + "Allah"), with the spelling they are compared in.
var compoundPrefix = map[string]string{
	"abd": "abdel", "abdel": "abdel", "abdul": "abdel", "abdal": "abdel", "abdu": "abdel",
	"abu": "abu", "abo": "abu", "abou": "abu", "aboul": "abu", "abul": "abu",
	"عبد": "عبد", "ابو": "ابو",
}

// lineage words between two names say "son" or "daughter of" and are often left out.
var lineage = map[string]bool{"bin": true, "ibn": true, "bint": true, "بن": true, "ابن": true, "بنت": true}

// honorific titles written before a name are no part of it.
var honorific = map[string]bool{"dr": true, "eng": true, "prof": true, "mr": true, "mrs": true, "ms": true, "engr": true,
	"د": true, "م": true, "ا": true, "دكتور": true, "دكتوره": true, "الدكتور": true, "الدكتوره": true, "مهندس": true, "مهندسه": true, "المهندس": true, "استاذ": true, "الاستاذ": true}

// nameSuffix are degrees and generations written after a name.
var nameSuffix = map[string]bool{"jr": true, "sr": true, "phd": true, "md": true, "msc": true, "mba": true, "ii": true, "iii": true}

// articles that carry no identity ("El-Sayed", "Al Sayed", "السيد").
var articles = map[string]bool{"el": true, "al": true, "ال": true}

// dinForms are the ways "El Din" is glued to the name before it.
var dinForms = []string{"eldin", "aldin", "eldeen", "aldeen", "eddine", "eddin", "uddin", "الدين"}

// rawWords splits a name into folded words without its titles ("Dr. Omar", "Prof. Dr. Omar") and suffixes (", PhD").
func rawWords(name string) []string {
	var raw []string
	for _, w := range strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) {
			return r
		}
		return ' '
	}, name)) {
		if w = foldWord(w); w != "" {
			raw = append(raw, w)
		}
	}
	for len(raw) >= 2 && honorific[raw[0]] && (raw[0] != "eng" || len(raw) >= 3) { // Eng is also a given name
		raw = raw[1:]
	}
	for len(raw) > 2 && nameSuffix[raw[len(raw)-1]] {
		raw = raw[:len(raw)-1]
	}
	return raw
}

// StripTitle removes the titles written before a name ("Dr. Seif Alsayed" -> "Seif Alsayed").
func StripTitle(name string) string {
	w := strings.Fields(name)
	for len(w) >= 2 && honorific[foldWord(strings.Trim(w[0], ".،,"))] && (len(w) >= 3 || foldWord(strings.Trim(w[0], ".")) != "eng") {
		w = w[1:]
	}
	return strings.Join(w, " ")
}

// nameTokens splits a name into comparable words: diacritics and titles removed, compound prefixes and articles joined to the
// word they belong to and written one way, "bin" between two names dropped, "El Din" as its own word.
func nameTokens(name string) []string {
	raw := rawWords(name)
	var out []string
	for i := 0; i < len(raw); i++ {
		w := raw[i]
		more := i+1 < len(raw)
		if lineage[w] && i > 0 && more { // Khalid bin Fahd = Khalid Fahd; a leading "Bin" is a name
			continue
		}
		if articles[w] && more && !(len(raw) == 2 && !arabicName(raw[1])) { // "Al Gore" is a first name and a family name
			i++
			w += raw[i]
		} else if pre := compoundPrefix[w]; pre != "" && more {
			i++
			if articles[raw[i]] && i+1 < len(raw) { // "abd el rahman"
				i++
			}
			next := raw[i]
			switch {
			case next == "allah" || next == "الله":
				if pre == "abdel" {
					pre = "abd"
				}
			case pre == "عبد": // Arabic writes the article: عبدالرحمن
				if !strings.HasPrefix(next, "ال") {
					next = "ال" + next
				}
			default: // "abd elrahman", "abu elmagd", "ابو المجد"
				next = bareWord(next)
			}
			w = pre + next
		}
		if len(groupsOf[w]) == 0 {
			for _, p := range [][2]string{{"abdul", "abdel"}, {"abdal", "abdel"}, {"aboul", "abu"}, {"abou", "abu"}, {"abo", "abu"}} {
				if rest, ok := strings.CutPrefix(w, p[0]); ok && len(rest) >= 4 { // one spelling for abdul/abdal/abdel + X and abou/abo/abu + X
					w = p[1] + rest
					break
				}
			}
			cut := false
			for _, suf := range dinForms { // Salaheldin = Salah El Din = Salah Eldin
				if rest, ok := strings.CutSuffix(w, suf); ok && (rest == "" || len([]rune(rest)) >= 3) {
					if rest != "" {
						out = append(out, rest)
					}
					out = append(out, "din")
					cut = true
					break
				}
			}
			if cut {
				continue
			}
		}
		if groupLevel(w, bareWord(w)) == 2 || len(groupsOf[w]) == 0 {
			w = bareWord(w)
		}
		out = append(out, w)
	}
	return out
}

// NameWords counts the words of a name that can tell people apart: "El Sayed" and "Dr. Seif" are one, "Omar El Sayed" is two.
func NameWords(name string) int { return len(nameTokens(name)) }

// NameKeys are index keys such that two names MatchNames calls strong share at least one.
func NameKeys(name string) []string {
	var out []string
	for _, w := range nameTokens(name) {
		out = append(out, w)
		for _, x := range []string{w, bareWord(w)} {
			out = append(out, x)
			for _, g := range groupsOf[x] {
				if !isTranslation(g) {
					out = append(out, "#"+strconv.Itoa(g))
				}
			}
		}
	}
	return out
}

// NameInText reports whether text (a headline, a picture title, a snippet) holds every word of one of the names, each as a whole
// word and in a spelling that counts as the same name.
func NameInText(text string, names ...string) bool {
	have := nameTokens(text)
	for _, n := range names {
		if want := nameTokens(n); len(want) > 0 && tokensCover(want, have) == 2 {
			return true
		}
	}
	return false
}

var skeletonDigraphs = strings.NewReplacer("kh", "x", "gh", "g", "sh", "s", "th", "s", "dh", "z", "ph", "f", "ch", "s", "ck", "k")
