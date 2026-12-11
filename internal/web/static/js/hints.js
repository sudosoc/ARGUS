"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Help text shown next to every option. Each entry says, in English and
// Arabic, what turning the option on (or filling the field in) will do.
window.UI = window.UI || {};

UI.HINTS = {
  // ------------------------------------------------------------- identifiers
  full_name: {
    en: "The person's full name. Runs name look-ups (Wikidata, ORCID, OpenAlex, GitHub users), name dorks on search engines (profiles, documents, CVs), and raises the confidence of any profile whose name matches.",
    ar: "الاسم الكامل للشخص. بيشغّل بحث بالاسم (Wikidata وORCID وOpenAlex وGitHub) وبحث dorks في محركات البحث (بروفايلات ومستندات وسير ذاتية)، وبيرفع ثقة أي بروفايل اسمه مطابق.",
  },
  username: {
    en: "A handle the person uses online. Probes 3,200+ platforms (up to 10,600 with the all depth), pulls real profile data (GitHub, Keybase, npm, Telegram, Steam…), reads commit e-mails, and follows verified cross-links to other accounts.",
    ar: "اسم مستخدم بيستعمله الشخص. بيفحص أكتر من 3,200 منصة (لحد 10,600 بعمق all)، وبيسحب بيانات البروفايل الحقيقية (GitHub وKeybase وnpm وTelegram وSteam…)، وبيقرأ إيميلات الـcommits، وبيتابع الروابط الموثّقة لحسابات تانية.",
  },
  alias: {
    en: "A nickname or 'known as' name. Generates handle variants (dark.knight, darkknight, dark_knight…), probes each everywhere, and searches the exact phrase on the web.",
    ar: "لقب أو اسم شهرة. بيولّد منه صيغ يوزرنيم (dark.knight وdarkknight…) ويفحص كل صيغة على المنصات، ويبحث عن العبارة بالظبط في الويب.",
  },
  email: {
    en: "Mail provider and MX, Gravatar profile, GitHub accounts and commits that use it, infostealer-exposure counts (counts only), web mentions verified by opening each page, and an investigation of its domain when it is not a public provider.",
    ar: "بيفحص مزوّد الإيميل والـMX، وبروفايل Gravatar، وحسابات وcommits على GitHub بنفس الإيميل، وظهور الإيميل في تسريبات infostealer (أعداد فقط)، وذكر الإيميل في الويب (بيتأكد بفتح كل صفحة)، وبيحقق في دومين الإيميل لو مش مزوّد عام زي Gmail.",
  },
  phone: {
    en: "International format (+CC…). Gives validity, country, area, line type (mobile/landline/VoIP), original carrier, time zones, all formats, and web mentions of the number verified on the page. Cannot reveal the owner by itself.",
    ar: "بالصيغة الدولية (+CC…). بيطلّع صلاحية الرقم والدولة والمنطقة ونوع الخط (موبايل/أرضي/VoIP) وشركة الاتصالات الأصلية والمناطق الزمنية وكل الصيغ، وذكر الرقم في الويب. مش بيكشف صاحب الرقم لوحده.",
  },
  domain: {
    en: "A domain, a website URL, or a pasted profile link. Domains get DNS, mail security, WHOIS/RDAP, subdomains, tech stack, contacts on the site, TLS, archived URLs, exposure and takeover checks. A profile link (x.com/handle) becomes a username.",
    ar: "دومين أو رابط موقع أو رابط بروفايل. الدومين بيتفحص DNS وأمان الإيميل وWHOIS/RDAP والـsubdomains والتقنيات وبيانات التواصل في الموقع وشهادة TLS والأرشيف والتسريبات واحتمالات الاستيلاء. رابط البروفايل (x.com/handle) بيتحوّل ليوزرنيم.",
  },
  ip: {
    en: "An IPv4/IPv6 address. Reverse DNS, ASN, registration owner, approximate location, ports/CVEs already indexed by Shodan (no scanning by SUDOSOC ARGUS), reputation, co-hosted domains and the TLS/web banner.",
    ar: "عنوان IP. بيطلّع الـreverse DNS والـASN وصاحب التسجيل والموقع التقريبي والبورتات والثغرات اللي مفهرسة عند Shodan (الأداة مش بتعمل scan)، والسمعة، والدومينات المشتركة، وبانر TLS والويب.",
  },
  asn: {
    en: "An autonomous system number (AS13335). Owner, announced IP prefixes, BGP neighbours and registration contacts.",
    ar: "رقم نظام مستقل (AS13335). بيطلّع المالك والـprefixes المعلنة وجيران BGP وجهات التسجيل.",
  },
  wallet: {
    en: "A Bitcoin or Ethereum/EVM address. Balance, transaction counts, first/last activity, contract status, ENS name, plus scam/abuse report dorks.",
    ar: "عنوان محفظة Bitcoin أو Ethereum. بيطلّع الرصيد وعدد المعاملات وأول وآخر نشاط ونوع العنوان واسم ENS، وبحث عن بلاغات النصب.",
  },
  company: {
    en: "An organisation name. Finds likely websites (verified against the live page), official legal-entity records (GLEIF), Wikipedia/Wikidata, the GitHub organisation, and company dorks (LinkedIn, registries, documents).",
    ar: "اسم شركة أو جهة. بيدوّر على مواقعها المحتملة (وبيتأكد من الصفحة نفسها) والسجلات الرسمية (GLEIF) وWikipedia/Wikidata ومنظمة GitHub وdorks خاصة بالشركات (LinkedIn وسجلات ومستندات).",
  },
  location: {
    en: "A city or country. Not an identifier by itself: it narrows name/company/alias searches, helps parse local-format phone numbers and corroborates profiles in the same place.",
    ar: "مدينة أو دولة. مش مدخل لوحده: بيضيّق البحث بالاسم والشركة واللقب، وبيساعد في تحليل أرقام الهاتف المحلية، وبيأكّد البروفايلات اللي في نفس المكان.",
  },

  coords: {
    en: "A place as latitude,longitude (for example 30.0444,31.2357). Finds the place's name, geotagged pictures and articles within 1-2 km (Wikimedia Commons, Wikipedia), and gives links to open map and photo searches. It never asks a social network for people at that point.",
    ar: "مكان بإحداثيات خط العرض,خط الطول (مثلاً 30.0444,31.2357). بيجيب اسم المكان وصور ومقالات موسومة جغرافياً في نطاق 1-2 كم (Wikimedia Commons وWikipedia) وروابط تفتح الخرائط وبحث الصور. مش بيسأل أي شبكة اجتماعية عن ناس في النقطة دي.",
  },
  period: {
    en: "A date or a period (YYYY-MM-DD). Looks for news that names the subject in that window (GDELT), the Internet Archive copy of the domain closest to it, what happened on that day, and builds Google / X searches limited to the period. Posts on social networks cannot be searched by date without an account, so those are links for you to open.",
    ar: "تاريخ أو فترة (YYYY-MM-DD). بيدوّر على أخبار بتذكر الشخص في الفترة دي (GDELT) وأقرب نسخة من الدومين في أرشيف الإنترنت وإيه اللي حصل في اليوم ده، وبيعمل بحث جوجل وX محدود بالفترة. بوستات السوشيال مينفعش تتبحث بالتاريخ من غير حساب، فبتتحط كروابط تفتحها إنت.",
  },
  files: {
    en: "Pictures (EXIF, GPS, OCR, fingerprints), documents (PDF, Word, Excel, PowerPoint, OpenDocument: hidden author data, text, e-mails, names) and videos (frames read with OCR, metadata). Files are read on this machine only; nothing is uploaded to any service. Up to 100 MB per picture or document, 500 MB per video.",
    ar: "صور (EXIF وGPS وOCR وبصمات) ومستندات (PDF وWord وExcel وPowerPoint وOpenDocument: بيانات المؤلف المخفية والنص والإيميلات والأسماء) وفيديوهات (إطارات بيتقرا النص منها وبيانات وصفية). الملفات بتتقرا على جهازك بس ومفيش حاجة بتترفع لأي خدمة. لحد 100MB للصورة أو المستند و500MB للفيديو.",
  },

  notes: {
    en: "Paste any text you can see but SUDOSOC ARGUS cannot fetch: a LinkedIn page copied from your own logged-in browser, a LinkedIn 'Save to PDF' export, a CV, a bio. It is parsed into a profile (employers, education, location, e-mail, skills) and joins the identity matching. Nothing is sent anywhere.",
    ar: "الصق أي نص تقدر تشوفه إنت لكن الأداة مش قادرة تجيبه: صفحة LinkedIn منسوخة من متصفحك وإنت عامل login، أو ملف 'Save to PDF' من LinkedIn، أو CV، أو نبذة. بيتحلل لبروفايل (شغل وتعليم ومكان وإيميل ومهارات) وبيدخل في مطابقة الهوية. مفيش حاجة بتتبعت لأي مكان.",
  },

  // -------------------------------------------------------------- intensity
  aggressive: {
    en: "Maximum coverage. Derives usernames from the name, verifies social hits with a canary test, follows leads 3 rounds deep (up to 25 leads) and runs up to 120 dorks. Slower and sends many more requests, but finds the most.",
    ar: "أقصى تغطية. بيولّد يوزرنيمات من الاسم، وبيتحقق من نتايج السوشيال باختبار canary، وبيتابع الخيوط 3 جولات (لحد 25 خيط) وبيشغّل لحد 120 dork. أبطأ وبيبعت طلبات أكتر بكتير، لكن بيلاقي أكتر.",
  },
  verify: {
    en: "Re-tests each social hit with a random username. If the site reports that random name as existing too, the hit is a false positive and is dropped. About one extra request per hit.",
    ar: "بيعيد اختبار كل نتيجة سوشيال بيوزرنيم عشوائي. لو الموقع قال إن الاسم العشوائي موجود كمان يبقى النتيجة غلط وتتشال. تقريباً طلب زيادة لكل نتيجة.",
  },
  derive: {
    en: "Builds likely usernames from the full name (jdoe, john.doe, johnd…) and probes them. Adds many requests and some false positives unless 'Verify' is on.",
    ar: "بيولّد يوزرنيمات محتملة من الاسم الكامل (jdoe وjohn.doe…) ويفحصها. بيزوّد طلبات كتير وممكن نتايج غلط إلا لو 'Verify' شغّال.",
  },
  browser: {
    en: "When LinkedIn refuses SUDOSOC ARGUS's own HTTP client, open the same public profile page with the Chrome / Chromium / Edge installed on this machine (headless, logged out, default settings, no stealth). If LinkedIn shows a sign-in wall or CAPTCHA it stops. The public view has name, headline, location, roles, schools, about and photo, but NOT e-mail or CV; for those paste your own logged-in view into the Notes box.",
    ar: "لو LinkedIn رفض الـHTTP بتاع الأداة، بيفتح نفس صفحة البروفايل العامة بالـChrome/Chromium/Edge المثبت عندك (headless، من غير login، إعدادات عادية، من غير تخفّي). لو ظهر جدار تسجيل دخول أو CAPTCHA بيقف. الصفحة العامة فيها الاسم والعنوان والمكان والوظائف والتعليم والنبذة والصورة، لكن مفيهاش الإيميل ولا الـCV؛ دول الصقهم في خانة Notes من صفحتك وإنت عامل login.",
  },
  follow_posts: {
    en: "Once the people are resolved, copies the public posts of the accounts found for the best match (GitHub, Mastodon, Bluesky, Reddit, Telegram, Instagram, YouTube, Medium, DEV, GitLab, Pinterest and more), at most 16 accounts, spaced out, never signed in. Namesakes and weak matches are never read. Places that show posts only after a sign-in (X, TikTok, Facebook, LinkedIn, Threads) are listed as gaps.",
    ar: "بعد ما الأشخاص يتحددوا، بيجيب البوستات العامة للحسابات اللي اتلاقت لأقرب شخص (GitHub وMastodon وBluesky وReddit وTelegram وInstagram وYouTube وMedium وDEV وGitLab وPinterest وغيرهم)، بحد أقصى 16 حساب، على مهل، ومن غير تسجيل دخول. الحسابات اللي بنفس الاسم بس والتطابق الضعيف مش بتتقري. المنصات اللي بتعرض البوستات بعد تسجيل الدخول بس (X وTikTok وFacebook وLinkedIn وThreads) بتتكتب كفجوات.",
  },
  no_pivot: {
    en: "Stops after the first pass. Emails, domains, IPs and usernames that are discovered are listed but not investigated further.",
    ar: "بيوقف بعد الجولة الأولى. الإيميلات والدومينات والـIPs واليوزرنيمات اللي اتلاقت بتتعرض بس من غير ما تتحقق أكتر.",
  },
  proxies: {
    en: "Routes requests through these proxies in turn (http:// or socks5://, one per line) to hide your address or avoid rate limits. Leave empty to connect directly.",
    ar: "بيمرّر الطلبات عبر البروكسيات دي بالدور (http:// أو socks5:// وواحد في كل سطر) لإخفاء عنوانك أو تفادي الحظر. سيبها فاضية للاتصال المباشر.",
  },

  // ---------------------------------------------------------------- modules
  site_tier: {
    en: "Scan strength: how many username sites the social collector probes. Each level contains the one before. 1 Quick: about 480 of the most visited sites. 2 Core: about 1,100 well-known sites (fast). 3 Extended: about 3,200 sites. 4 Wide: about 5,400, adds template-based sites that are not forums. 5 All (default): about 10,600 sites, nothing left out (slower, many more requests, more false leads to verify).",
    ar: "قوة الفحص: عدد مواقع اليوزرنيم اللي بيفحصها collector السوشيال، وكل مستوى بيشمل اللي قبله. 1 Quick: حوالي 480 من أشهر المواقع. 2 Core: حوالي 1,100 موقع معروف (سريع). 3 Extended: حوالي 3,200 موقع. 4 Wide: حوالي 5,400 بيضيف المواقع القالبية اللي مش منتديات. 5 All (الافتراضي): حوالي 10,600 موقع من غير ما نسيب حاجة (أبطأ وطلبات أكتر ونتايج محتاجة تحقق أكتر).",
  },
  "mod:iddecode": {
    en: "Needs a username, e-mail or an ID found in a profile. Decodes platform IDs (Discord, X, Instagram…) into creation timestamps and other embedded facts.",
    ar: "محتاج يوزرنيم أو إيميل أو ID متلاقي في بروفايل. بيفك شفرة IDs المنصات (Discord وX وInstagram…) لتواريخ إنشاء وبيانات تانية مدمجة فيها.",
  },
  "mod:keys": {
    en: "Needs an e-mail or username. Looks for public PGP / SSH / signing keys tied to the identifier and lists their fingerprints and associated identities.",
    ar: "محتاج إيميل أو يوزرنيم. بيدوّر على مفاتيح PGP وSSH وتوقيع عامة مرتبطة بالمعرّف وبيعرض البصمات والهويات المرتبطة.",
  },
  "mod:lookalike": {
    en: "Needs a domain. Generates look-alike domains (typos, homoglyphs) and reports which are registered, to spot phishing or impersonation.",
    ar: "محتاج دومين. بيولّد دومينات شبيهة (أخطاء كتابة وحروف متشابهة) وبيقول أنهي منها مسجّل، لكشف التصيّد أو انتحال الهوية.",
  },
  "mod:webhistory": {
    en: "Needs a domain or URL. Reads web-archive history and analytics / tracking-ID history to show what a site was and which other sites share its IDs.",
    ar: "محتاج دومين أو رابط. بيقرأ تاريخ الأرشيف وتاريخ معرّفات التتبع ليوضح كان إيه الموقع وأنهي مواقع تانية بتشاركه نفس المعرّفات.",
  },
  "mod:sanctions": {
    en: "Needs a name or company. Screens public sanctions and watch-lists. A hit is only a possible match: always verify manually.",
    ar: "محتاج اسم أو شركة. بيفحص قوائم العقوبات والمراقبة العامة. النتيجة مجرد تطابق محتمل: لازم تتأكد منها يدويًا.",
  },
  "mod:bskygraph": {
    en: "Needs a username. Reads the public Bluesky social graph (followers, follows, mutuals) to show who the account is connected to.",
    ar: "محتاج يوزرنيم. بيقرأ الشبكة الاجتماعية العامة على Bluesky (المتابعون والمتابَعون والمشتركون) ليوضح الحساب مرتبط بمين.",
  },
  "mod:ahmia": {
    en: "Needs a username, e-mail or domain. Searches Ahmia, the public index of .onion sites, on the normal web. No Tor is used and no .onion page is opened. A hit is a mention to look at, not proof.",
    ar: "محتاج يوزرنيم أو إيميل أو دومين. بيدوّر في Ahmia، الفهرس العام لمواقع .onion، من الإنترنت العادي. مفيش Tor ومفيش صفحة .onion بتتفتح. النتيجة إشارة تبص عليها، مش دليل.",
  },
  "mod:ens": {
    en: "Needs an Ethereum wallet or a .eth name. Reads the ENS name and the text records its owner set (website, X, GitHub, e-mail), and the public Farcaster account tied to the same wallet.",
    ar: "محتاج محفظة Ethereum أو اسم .eth. بيقرأ اسم ENS والسجلات اللي صاحبه حطها (موقع، X، GitHub، إيميل)، وحساب Farcaster العام المربوط بنفس المحفظة.",
  },
  "mod:codesearch": {
    en: "Needs a username, e-mail or domain. Searches public code repositories for the identifier (config files, commits, leaked references).",
    ar: "محتاج يوزرنيم أو إيميل أو دومين. بيدوّر في مستودعات الكود العامة عن المعرّف (ملفات إعدادات وcommits وإشارات مسرّبة).",
  },
  "mod:social": {
    en: "Needs a username/alias. Checks 3,200+ platforms (up to 10,600 with the all depth) by status code and page content, and adds title/bio/avatar when the page has them. Sends one request per site.",
    ar: "محتاج يوزرنيم/لقب. بيفحص أكتر من 3,200 منصة (لحد 10,600 بعمق all) بكود الاستجابة ومحتوى الصفحة، وبيضيف العنوان والبايو والصورة لو موجودين. طلب واحد لكل موقع.",
  },
  "mod:profiles": {
    en: "Needs a username. Pulls structured profile data (real name, location, company, websites, e-mails, linked accounts) from ~20 platforms and scores each profile so unrelated people with the same handle are not mixed in.",
    ar: "محتاج يوزرنيم. بيسحب بيانات البروفايل (الاسم الحقيقي والمكان والشركة والمواقع والإيميلات والحسابات المرتبطة) من حوالي 20 منصة، وبيقيّم كل بروفايل عشان ما يتخلطش ناس مختلفين بنفس اليوزرنيم.",
  },
  "mod:domain": {
    en: "Needs a domain. DNS, SPF/DMARC, WHOIS/RDAP, subdomains, website tech, contacts, TLS, archived URLs, stealer-log counts and takeover candidates. Many requests to public sources and (lightly) to the site itself.",
    ar: "محتاج دومين. بيفحص DNS وSPF/DMARC وWHOIS والـsubdomains وتقنيات الموقع وبيانات التواصل وTLS والأرشيف وأعداد التسريبات واحتمالات الاستيلاء. طلبات كتير لمصادر عامة وطلبات خفيفة للموقع نفسه.",
  },
  "mod:ip": {
    en: "Needs an IP. Passive look-ups only: DNS, RDAP, Shodan InternetDB, GreyNoise, plus one TLS handshake and one web request to the address itself.",
    ar: "محتاج IP. بحث سلبي بس: DNS وRDAP وShodan InternetDB وGreyNoise، وطلب TLS واحد وطلب ويب واحد للعنوان نفسه.",
  },
  "mod:asn": {
    en: "Needs an ASN. Holder, announced prefixes, neighbours and contacts from RIPEstat and RDAP.",
    ar: "محتاج ASN. بيطلّع المالك والـprefixes والجيران وجهات التواصل من RIPEstat وRDAP.",
  },
  "mod:company": {
    en: "Needs a company name. Verified website candidates, GLEIF legal records, Wikipedia/Wikidata and GitHub org.",
    ar: "محتاج اسم شركة. مواقع محتملة متحقق منها، وسجلات GLEIF الرسمية، وWikipedia/Wikidata، ومنظمة GitHub.",
  },
  "mod:images": {
    en: "Hunts for pictures of the subject: avatars of the username on ~18 services (through the public resolver unavatar.io, which receives the handle) and web image search for the quoted name, keeping only results whose page title contains the name. Results are shown as UNVERIFIED candidates: a handle or a common name can belong to someone else.",
    ar: "بيدوّر على صور الشخص: صور اليوزرنيم على حوالي 18 خدمة (عن طريق unavatar.io اللي بيستلم اليوزرنيم) وبحث صور على الويب بالاسم بين علامتين تنصيص، وبيسيب بس النتايج اللي عنوان صفحتها فيه الاسم. النتايج بتظهر كمرشّحين غير مؤكدين: اليوزرنيم أو الاسم الشائع ممكن يكون لحد تاني.",
  },
  "mod:activity": {
    en: "Needs a username. Reads only the timestamps of the account's public activity on GitHub, Hacker News, Wikipedia, Codeforces, Bluesky, Mastodon and Lichess (only accounts tied to the matched person count) and finds the quietest stretch of the day, assumed to be local night, to estimate the person's timezone. It feeds the Location tab. Weak for shift workers, bots and travellers.",
    ar: "محتاج يوزرنيم. بيقرأ بس توقيتات نشاط الحساب العام على GitHub وHacker News ويدوّر على أهدأ فترة في اليوم (بتتحسب إنها الليل عنده) عشان يقدّر المنطقة الزمنية. بيغذّي تاب Location. ضعيف مع اللي بيشتغل بنظام ورديات أو بوتات أو كتير السفر.",
  },
  "mod:breach": {
    en: "Needs an e-mail. Looks the address up in the public XposedOrNot breach index and lists which leaks it appears in, the years and the kinds of data exposed (never the data itself). Useful to see how long an address has been in use and which services the person had accounts with.",
    ar: "محتاج إيميل. بيدوّر على الإيميل في فهرس XposedOrNot العام للتسريبات وبيعرض أي تسريبات ظهر فيها وسنواتها وأنواع البيانات المتسرّبة (مش البيانات نفسها). مفيد تعرف الإيميل شغال من إمتى وكان له حسابات على أنهي خدمات.",
  },
  "mod:sitefiles": {
    en: "Needs a domain. Reads what a website publishes about itself and its people: humans.txt (credits and contacts), ads.txt (advertising accounts that link a site to its owner and sister sites), the public WordPress author list (names and login slugs) and RSS / Atom feed authors.",
    ar: "محتاج دومين. بيقرأ اللي الموقع بينشره عن نفسه وعن ناسه: humans.txt (أسماء الفريق والتواصل)، وads.txt (حسابات الإعلانات اللي بتربط الموقع بصاحبه ومواقعه التانية)، وقايمة كتّاب WordPress العامة (الأسماء وأسماء الدخول)، وكتّاب خلاصات RSS/Atom.",
  },
  "mod:bizreg": {
    en: "Needs a company name. Queries official business registers with open APIs (France and Norway): registration number, address, activity, size, founding date and, for France, the named officers. Results are for similar names too, so check the number and address.",
    ar: "محتاج اسم شركة. بيسأل سجلات الشركات الرسمية اللي ليها API مفتوح (فرنسا والنرويج): رقم التسجيل والعنوان والنشاط والحجم وتاريخ التأسيس، وفي فرنسا أسماء المسؤولين. بيطلّع كمان شركات بأسماء مشابهة فراجع الرقم والعنوان.",
  },
  "mod:mentions": {
    en: "Needs a full name. Searches the open GDELT news index for articles from roughly the last year whose headline names the person. Because a name is not an identity, each headline is checked against your company, place or e-mail domain: matches are marked with a tick, the rest stay unverified. It covers press mentions only, so many private people return nothing.",
    ar: "محتاج اسم كامل. بيدوّر في فهرس GDELT المفتوح للأخبار عن مقالات آخر سنة تقريباً عنوانها فيه اسم الشخص. وعشان الاسم مش هوية، كل عنوان بيتقارن بالشركة أو المكان أو دومين الإيميل اللي دخلتهم: المطابق بيتعلّم بعلامة صح والباقي يفضل غير مؤكد. بيغطي الأخبار بس، فناس كتير عاديين مش هتطلع لهم نتايج.",
  },
  "mod:devtrace": {
    en: "Needs a username or e-mail. Reads what developers leave in public without noticing: the names and e-mails in an account's recent public commits, the e-mails on its GPG keys (GitHub marks which are verified), public organisations, main languages and topics, npm / RubyGems maintainer details, and PGP keyserver identities for an e-mail. GitHub allows only 60 anonymous requests per hour.",
    ar: "محتاج يوزرنيم أو إيميل. بيقرأ اللي المطورين بيسيبوه علني من غير ما ياخدوا بالهم: أسماء وإيميلات الـcommits العامة الأخيرة، وإيميلات مفاتيح GPG (وGitHub بيعلّم المؤكد منها)، والمنظمات العامة واللغات والمواضيع، وبيانات مشرفي حزم npm وRubyGems، وهويات مفاتيح PGP على سيرفرات المفاتيح. GitHub بيسمح بـ60 طلب بس في الساعة من غير تسجيل.",
  },
  "mod:docmeta": {
    en: "Needs a domain (or document links). Downloads up to 12 PDF / Word / Excel / PowerPoint / OpenDocument files the site itself links to (homepage and sitemap) and reads their hidden metadata: author, last person who saved it, organisation, software and dates. Often reveals real staff names and login names. Only the metadata is read, nothing is stored.",
    ar: "محتاج دومين (أو روابط ملفات). بينزّل لحد 12 ملف PDF/Word/Excel/PowerPoint/OpenDocument الموقع نفسه حاطط لينكاتها (الصفحة الرئيسية وsitemap) ويقرأ الميتاداتا المخفية: المؤلف وآخر واحد حفظ الملف والمؤسسة والبرنامج والتواريخ. كتير بتكشف أسماء موظفين حقيقية وأسماء دخولهم. بيقرأ الميتاداتا بس ومفيش حاجة بتتخزن.",
  },
  "mod:records": {
    en: "Needs a full name, a domain or an IP. Searches SEC EDGAR filings that name the person (officers, directors and big shareholders of US-listed companies, with the companies and dates) and urlscan.io's public scan history of a domain or IP (past IP addresses, hosting networks, servers, other domains on the same IP).",
    ar: "محتاج اسم كامل أو دومين أو IP. بيدوّر في ملفات SEC EDGAR اللي فيها اسم الشخص (مسؤولين ومديرين وكبار المساهمين في شركات أمريكية مدرجة، مع الشركات والتواريخ) وفي تاريخ urlscan.io العام للدومين أو الـIP (عناوين IP سابقة وشبكات الاستضافة والسيرفرات ودومينات تانية على نفس الـIP).",
  },
  "mod:people": {
    en: "Needs a full name (2+ words), a LinkedIn link or pasted text. Finds candidate profiles (LinkedIn public view when LinkedIn allows it, ORCID, Wikidata, OpenAlex, GitHub, CV documents) and keeps different people with the same name apart.",
    ar: "محتاج اسم كامل (كلمتين أو أكتر) أو رابط LinkedIn أو نص ملصوق. بيجيب بروفايلات مرشحة (LinkedIn العام لو سمح، وORCID وWikidata وOpenAlex وGitHub وملفات CV) وبيفصل الناس اللي بنفس الاسم عن بعض.",
  },
  "mod:footprint": {
    en: "Needs an e-mail or phone. MX/provider, Gravatar, GitHub, stealer-log exposure, and web mentions verified by fetching each result page.",
    ar: "محتاج إيميل أو هاتف. MX والمزوّد وGravatar وGitHub وظهور الإيميل في التسريبات، وذكره في الويب مع التأكد بفتح كل صفحة.",
  },
  "mod:phone": {
    en: "Needs a phone number. Offline libphonenumber analysis: validity, country, area, line type, carrier, time zones. Sends no requests.",
    ar: "محتاج رقم هاتف. تحليل offline بمكتبة libphonenumber: الصلاحية والدولة والمنطقة والنوع والشركة والمناطق الزمنية. مش بيبعت أي طلبات.",
  },
  "mod:crypto": {
    en: "Needs a wallet address. Reads public block explorers: balance, activity, ENS name.",
    ar: "محتاج عنوان محفظة. بيقرأ مستكشفات البلوكتشين العامة: الرصيد والنشاط واسم ENS.",
  },
  "mod:dorks": {
    en: "Works with any input. Generates search-engine dorks and scrapes Brave/Bing/DuckDuckGo/Google (slowly, rate-limited). Engines that block scraping are skipped. Results are leads to verify.",
    ar: "بيشتغل مع أي مدخل. بيولّد dorks ويسحب نتايج Brave/Bing/DuckDuckGo/Google ببطء. المحركات اللي بتحجب بتتخطى. النتايج دي خيوط محتاجة تأكيد.",
  },
  "mod:syswrap": {
    en: "Runs installed external tools (whois, dig, theHarvester, subfinder, whatweb, sherlock, maigret, holehe, phoneinfoga) and parses their output. Tools that are not installed are reported, not failed. With an e-mail, holehe tests which sites have an account for that address by touching their sign-up / reset forms (it is built not to notify the owner, but it does contact those sites, so use it only on addresses you are entitled to check).",
    ar: "بيشغّل الأدوات الخارجية المتسطبة (whois وdig وtheHarvester وsubfinder وwhatweb وsherlock وmaigret وholehe وphoneinfoga) وبيحلل ناتجها. الأدوات غير المتسطبة بتتبلّغ بس.",
  },
};
