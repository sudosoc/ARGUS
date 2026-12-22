// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package identity

// moreGroups extends the spelling dictionary: more Arabic given names and
// surnames, and international names with their common short forms.
var moreGroups = []string{
	// Arabic given names
	"abdelmoneim abdulmonem abdelmoniem عبدالمنعم", "abdelkarim abdulkarim abdelkrim عبدالكريم", "abdelmalek abdulmalik عبدالملك",
	"abdelwahab abdulwahab عبدالوهاب", "abdelnasser abdulnasser abdelnaser عبدالناصر", "abdelghani abdulghani عبدالغني",
	"abdelhady abdulhadi عبدالهادي", "abdelsalam abdulsalam عبدالسلام", "abdelmohsen abdulmohsen عبدالمحسن", "abdelrazek abdulrazzaq عبدالرازق",
	"abdelaziz abdulaziz abdelazez عبدالعزيز", "abdelkader abdulqader abdelkadir عبدالقادر", "abdelhalim abdulhalim عبدالحليم",
	"mahmoud mahmood محمود", "abdo abdou عبده", "hamdy hamdi حمدي", "hamada hamdah حمادة", "mido ميدو", "mehdi mahdi مهدي",
	"moataz moutaz معتز", "moaz muaz معاذ", "mu'tasim mutasem معتصم", "mohab muhab مهاب", "medhat midhat مدحت", "mounir munir منير",
	"nasser nasir ناصر", "naser nasser ناصر", "nashat nashaat نشأت", "nagy naji ناجي", "nagi najy ناجي", "nabeel nabil نبيل",
	"hatem hatim حاتم", "haitham hayetham هيثم", "hisham hesham هشام", "hossam husam حسام", "hamed حامد", "hamid hameed حميد", "hamza hamzah حمزة",
	"ragab rajab رجب", "ramadan ramadhan رمضان", "ramy rami رامي", "reda rida رضا", "rashad رشاد", "rashid rasheed راشد رشيد", "refaat rifaat رفعت",
	"saber sabir صابر", "sabry sabri صبري", "said saeed سعيد", "salah salah صلاح", "salman سلمان", "sami samy سامي", "sameh sameh سامح",
	"sayed sayyed سيد", "shady shadi شادي", "shaker shakir شاكر", "shawky shawqi شوقي", "sobhy subhi صبحي", "tamer tamir تامر",
	"tawfik tawfiq توفيق", "wagdy wajdi وجدي", "wael wail وائل", "yahya yehia يحيى", "yasser yasir ياسر", "younis yunis يونس",
	"zaki zaky زكي", "zakaria zakariya zakariyya زكريا", "zeyad ziad زياد", "walid waleed وليد", "mansour mansur منصور", "marwan merwan مروان",
	"mazen mazin مازن", "moustafa mostafa مصطفى", "mohy muhy محيي", "morad murad مراد", "mosaad mosaed مساعد", "nour noor نور",
	"ola ula علا", "dina deena دينا", "doaa duaa دعاء", "eman iman ايمان", "esraa israa اسراء", "heba hiba هبة", "hend hind هند",
	"huda hoda هدى", "laila layla ليلى", "lamia lamya لمياء", "mai may مي", "marwa marwah مروة", "mona muna منى", "nada ندى", "nadia nadya نادية",
	"naglaa naglaa نجلاء", "nahla nahla نهلة", "noha nuha نهى", "rania rania رانيا", "reem rim ريم", "rasha rasha رشا", "salma selma سلمى",
	"samar samar سمر", "shaimaa shaima شيماء", "sherine shirin شيرين", "soha suha سها", "suzan susan سوزان", "wafaa wafa وفاء", "yasmine yasmin ياسمين",
	"zeinab zainab زينب", "amal amel امل", "amira ameera اميرة", "aya ayah اية", "basma basma بسمة", "farida farida فريدة", "ghada ghada غادة",
	// common Arabic surnames (shown as written, equivalents across spellings)
	"hassan hasan حسن", "hussein husain حسين", "mahmoud mahmood محمود", "mohamed mohammed محمد", "ibrahim ibraheem ابراهيم",
	"abdelrahman abderrahman عبدالرحمن", "elshazly shazly الشاذلي", "elsayed sayed السيد", "elsherif sherif الشريف", "eltahan tahan الطحان",
	"alharbi harbi الحربي", "alqahtani qahtani القحطاني", "alotaibi otaibi العتيبي", "alghamdi ghamdi الغامدي", "alshehri shehri الشهري",
	"seif saif sayf seyf سيف", "khalil khaleel خليل", "fahd fahad فهد", "faisal faysal feisal فيصل", "turki turky تركي", "noura nourah nora نورة",
	"fares faris فارس", "taha طه", "alaa علاء", "diaa ضياء", "elham ilham الهام", "elias ilyas الياس", "rana رنا", "lina leena لينا", "hala هالة",
	"ghanem ghanim غانم", "fathy fathi فتحي", "fawzy fawzi فوزي", "shokry shoukry shukri شكري", "lotfy lotfi لطفي", "metwally metwalli متولي", "shaaban shaban شعبان",
	"gomaa jumaa جمعة", "eid عيد", "atef عاطف", "ashour عاشور", "bahaa baha بهاء", "badr بدر", "nasr نصر", "ragheb راغب", "sultan سلطان", "majed majid ماجد",
	"abdellatif abdullatif عبداللطيف", "abdelmaksoud abdulmaqsoud عبدالمقصود", "abubakr abubaker ابوبكر", "sabah صباح", "hanan حنان", "hanaa هناء", "mervat mirvat ميرفت", "nermin nermine نرمين",
	"elmasry almasri elmasri almasry masry المصري", "elgendy elguindy algendy algindi الجندي", "khoury khouri خوري", "haddad حداد", "nassar نصار",
	"almutairi mutairi المطيري", "elnaggar alnajjar naggar najjar النجار", "elbanna albanna banna البنا", "elshenawy shenawy الشناوي", "zaghloul zaghlul زغلول",
	"alsubaie subaie السبيعي", "aldosari dosari الدوسري", "alzahrani zahrani الزهراني", "almalki malki المالكي",
	// international names and short forms
	"alexandra alex sasha", "alexei alexey alexei aleksei", "andrei andrey", "anna ann anne", "~anna hannah", "~carlos charles", "carlos carlito",
	"catherine katherine kathryn katharine", "~catherine katarina", "christian christiaan", "daniel danny dan", "dmitri dmitry dmitriy", "elena helen yelena",
	"francis frank", "~francesco francis franz francisco", "gabriel gabe", "~giovanni john johann juan jean ivan", "henry harry hank", "isabella isabel isabelle",
	"jacob jake yakov", "joseph josef", "~joseph jose giuseppe yusuf", "lucas lukas", "~lucas luke luca", "marc mark", "marcus markus", "~marco marc markus", "~maria mary marie",
	"~mikhail michael michel miguel mikael", "nicolas nicholas nikolas", "~nicolas nikolai nikola", "~pablo paul pavel paolo", "~pedro peter pierre pyotr",
	"rafael raphael raffaele", "ricardo riccardo", "~ricardo richard", "sergey sergei serge", "~stefan stephen stefano", "viktor victor vittorio",
	"vladimir vlad volodymyr", "yuri yury", "~yuri george jurgen", "zhang chang", "wang wong", "li lee", "chen chan", "wei way", "lin lim",
}

var _ = func() bool { nameGroups = append(nameGroups, moreGroups...); return true }()
