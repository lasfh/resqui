package variable

import (
	"slices"
	"strings"
)

// Vocabulários das variáveis dinâmicas, em inglês porque o Postman as gera
// sempre nesse idioma. O que precisa bater com ele é a FORMA do valor (um
// prenome, três palavras latinas, um código de moeda), não a lista de onde ele
// sai: as listas pequenas estão inteiras, e as grandes — nomes, logradouros,
// países, moedas, tipos MIME, jargão, slogans, lorem — vêm reduzidas, porque
// cem prenomes produzem um {{$randomFirstName}} tão bom quanto três mil.
//
// Regra para quem mexer aqui: nenhuma entrada com aspas duplas, barra invertida
// ou caractere de controle. O valor entra cru no corpo da requisição, e um
// desses quebraria o JSON de quem escreveu "nome": "{{$randomLastName}}". Um
// teste confere a regra em todas as listas.

// ---- Texto, cores e as listas técnicas ----

var colors = []string{ // 31
	"red", "green", "blue", "yellow", "purple", "mint green", "teal", "white",
	"black", "orange", "pink", "grey", "maroon", "violet", "turquoise", "tan",
	"sky blue", "salmon", "plum", "orchid", "olive", "magenta", "lime", "ivory",
	"indigo", "gold", "fuchsia", "cyan", "azure", "lavender", "silver",
}

var abbreviations = []string{ // 29
	"TCP", "HTTP", "SDD", "RAM", "GB", "CSS", "SSL", "AGP",
	"SQL", "FTP", "PCI", "AI", "ADP", "RSS", "XML", "EXE",
	"COM", "HDD", "THX", "SMTP", "SMS", "USB", "PNG", "SAS",
	"IB", "SCSI", "JSON", "XSS", "JBOD",
}

var techAdjectives = []string{ // 18
	"auxiliary", "primary", "back-end", "digital", "open-source", "virtual",
	"cross-platform", "redundant", "online", "haptic", "multi-byte", "bluetooth",
	"wireless", "1080p", "neural", "optical", "solid state", "mobile",
}

var techNouns = []string{ // 24
	"driver", "protocol", "bandwidth", "panel", "microchip", "program", "port", "card",
	"array", "interface", "system", "sensor", "firewall", "hard drive", "pixel", "alarm",
	"feed", "monitor", "application", "transmitter", "bus", "circuit", "capacitor", "matrix",
}

var techVerbs = []string{ // 18
	"back up", "bypass", "hack", "override", "compress", "copy", "navigate", "index",
	"connect", "generate", "quantify", "calculate", "synthesize", "input", "transmit",
	"program", "reboot", "parse",
}

var ingVerbs = []string{ // 16
	"backing up", "bypassing", "hacking", "overriding", "compressing", "copying",
	"navigating", "indexing", "connecting", "generating", "quantifying", "calculating",
	"synthesizing", "transmitting", "programming", "parsing",
}

// phraseTemplates são as formas de $randomPhrase: uma frase técnica terminada
// em "!", com lacunas preenchidas das listas acima. As lacunas usam a sintaxe
// de marcadores do próprio pacote, e cada uma sorteia de novo.
var phraseTemplates = []string{
	"We need to {{verb}} the {{adjective}} {{abbreviation}} {{noun}}!",
	"Remember to {{verb}} the {{adjective}} {{noun}} before {{ingverb}} the {{abbreviation}} {{noun}}!",
	"The {{adjective}} {{noun}} is down, so {{verb}} the {{abbreviation}} {{noun}} right away!",
	"After {{ingverb}} the {{noun}}, {{verb}} the {{adjective}} {{abbreviation}} {{noun}} again!",
	"Let us {{verb}} the {{adjective}} {{noun}} and then {{verb}} the {{abbreviation}} {{noun}}!",
	"Stop {{ingverb}} the {{noun}} and {{verb}} the {{adjective}} {{abbreviation}} {{noun}} instead!",
	"Without the {{adjective}} {{abbreviation}} {{noun}}, nobody can {{verb}} the {{noun}}!",
	"Just {{verb}} the {{abbreviation}} {{noun}}, then start {{ingverb}} the {{adjective}} {{noun}}!",
}

// ---- Internet ----

var locales = []string{ // 128
	"af", "am", "an", "ar", "ast", "az", "be", "bg", "bh", "bn", "br", "bs", "ca", "ceb", "ckb", "co",
	"cs", "cy", "da", "de", "el", "en", "eo", "es", "et", "eu", "fa", "fi", "fil", "fo", "fr", "fy",
	"ga", "gd", "gl", "gn", "gu", "ha", "haw", "he", "hi", "hmn", "hr", "ht", "hu", "hy", "ia", "id",
	"ig", "is", "it", "ja", "jv", "ka", "kk", "km", "kn", "ko", "ku", "ky", "la", "lb", "ln", "lo",
	"lt", "lv", "mg", "mi", "mk", "ml", "mn", "mo", "mr", "ms", "mt", "my", "nb", "ne", "nl", "nn",
	"no", "ny", "oc", "om", "or", "pa", "pl", "ps", "pt", "qu", "rm", "ro", "ru", "sd", "sh", "si",
	"sk", "sl", "sm", "sn", "so", "sq", "sr", "st", "su", "sv", "sw", "ta", "te", "tg", "th", "ti",
	"tk", "to", "tr", "tt", "tw", "ug", "uk", "ur", "uz", "vi", "wa", "xh", "yi", "yo", "zh", "zu",
}

var protocols = []string{"http", "https"}

var domainSuffixes = []string{"com", "biz", "info", "name", "net", "org"}

var emailProviders = []string{"gmail.com", "yahoo.com", "hotmail.com"}

// exampleDomains são os reservados pela RFC 2606: um e-mail gerado com eles
// nunca chega à caixa de alguém.
var exampleDomains = []string{"example.org", "example.com", "example.net"}

// platforms preenche o trecho entre parênteses de um User-Agent.
var platforms = []string{
	"Windows NT 10.0; Win64; x64",
	"Windows NT 6.1; Win64; x64",
	"Macintosh; Intel Mac OS X 10_15_7",
	"X11; Linux x86_64",
	"X11; Ubuntu; Linux x86_64",
}

// ---- Nomes ----

var firstNames = []string{
	"Aaliyah", "Aaron", "Abigail", "Adam", "Adrian", "Aiden", "Alexa", "Alia",
	"Alice", "Allan", "Amelia", "Anais", "Andrew", "Anna", "Anthony", "Aria",
	"Austin", "Ava", "Benjamin", "Brandon", "Caleb", "Cameron", "Carter", "Charlotte",
	"Chloe", "Christian", "Claire", "Connor", "Daisy", "Daniel", "David", "Dylan",
	"Eleanor", "Elijah", "Elizabeth", "Ella", "Emily", "Emma", "Ethan", "Evan",
	"Evelyn", "Gabriel", "Grace", "Gracie", "Hannah", "Harper", "Henry", "Isaac",
	"Isabella", "Jack", "Jackson", "Jacob", "James", "Jarrell", "Jason", "John",
	"Jonathon", "Jordan", "Joseph", "Joshua", "Julia", "Kaylee", "Kevin", "Layla",
	"Leah", "Liam", "Lillian", "Lily", "Logan", "Lottie", "Lucas", "Lucy",
	"Luke", "Madison", "Maria", "Mason", "Matthew", "Mckenna", "Mia", "Michael",
	"Natalie", "Nathan", "Noah", "Nora", "Oliver", "Olivia", "Owen", "Pablo",
	"Penelope", "Riley", "Ryan", "Samuel", "Sarah", "Scarlett", "Sophia", "Stella",
	"Talon", "Thomas", "Victoria", "Violet", "Wilhelmine", "William", "Wyatt", "Zoe",
}

var lastNames = []string{
	"Abbott", "Adams", "Anderson", "Armstrong", "Bailey", "Baker", "Barrows", "Bauch",
	"Becker", "Bergstrom", "Bernhard", "Bins", "Boyle", "Bradtke", "Brown", "Carroll",
	"Carter", "Cole", "Collins", "Conroy", "Cummings", "Davis", "Dicki", "Douglas",
	"Emard", "Erdman", "Feeney", "Fisher", "Franecki", "Friesen", "Gibson", "Grady",
	"Graham", "Green", "Gutkowski", "Hahn", "Hansen", "Harris", "Hartmann", "Harvey",
	"Hayes", "Heller", "Hermann", "Hills", "Hoppe", "Howell", "Jacobs", "Johns",
	"Johnson", "Jones", "Kassulke", "Keeling", "Kemmer", "King", "Klein", "Koch",
	"Kuhn", "Kunze", "Lang", "Larson", "Lehner", "Lind", "Marks", "Mayer",
	"Miller", "Mills", "Moore", "Morar", "Murphy", "Nader", "Nolan", "Olson",
	"Parker", "Pfeffer", "Quitzon", "Reilly", "Reynolds", "Roberts", "Rowe", "Russel",
	"Schaden", "Schmidt", "Schultz", "Simonis", "Smith", "Smitham", "Spinka", "Stark",
	"Stokes", "Thompson", "Turner", "Upton", "Volkman", "Walker", "Walsh", "Ward",
	"Weber", "White", "Wilkinson", "Williamson", "Wolf", "Yost", "Zieme",
}

var namePrefixes = []string{"Mr.", "Mrs.", "Ms.", "Miss", "Dr."}

var nameSuffixes = []string{"Jr.", "Sr.", "I", "II", "III", "IV", "V", "MD", "DDS", "PhD", "DVM"}

// ---- Profissão ----

// jobDescriptors repete "Dynamic" porque a lista original repete: é o que dá
// a essa palavra o dobro da chance das outras.
var jobDescriptors = []string{ // 22
	"Lead", "Senior", "Direct", "Corporate", "Dynamic", "Future", "Product", "National",
	"Regional", "District", "Central", "Global", "Customer", "Investor", "Dynamic",
	"International", "Legacy", "Forward", "Internal", "Human", "Chief", "Principal",
}

var jobAreas = []string{ // 37
	"Solutions", "Program", "Brand", "Security", "Research", "Marketing", "Directives",
	"Implementation", "Integration", "Functionality", "Response", "Paradigm", "Tactics",
	"Identity", "Markets", "Group", "Division", "Applications", "Optimization", "Operations",
	"Infrastructure", "Intranet", "Communications", "Web", "Branding", "Quality", "Assurance",
	"Mobility", "Accounts", "Data", "Creative", "Configuration", "Accountability",
	"Interactions", "Factors", "Usability", "Metrics",
}

var jobTypes = []string{ // 25
	"Supervisor", "Associate", "Executive", "Liaison", "Officer", "Manager", "Engineer",
	"Specialist", "Director", "Coordinator", "Administrator", "Architect", "Analyst",
	"Designer", "Planner", "Orchestrator", "Technician", "Developer", "Producer",
	"Consultant", "Assistant", "Facilitator", "Agent", "Representative", "Strategist",
}

// ---- Endereço ----

var cityPrefixes = []string{"North", "East", "West", "South", "New", "Lake", "Port"} // 7

// citySuffixes vão colados ao nome (Spinka + haven). "mouth" aparece duas
// vezes, como na lista original.
var citySuffixes = []string{ // 19
	"town", "ton", "land", "ville", "berg", "burgh", "borough", "bury",
	"view", "port", "mouth", "stad", "furt", "chester", "mouth", "fort",
	"haven", "side", "shire",
}

var streetSuffixes = []string{
	"Alley", "Avenue", "Boulevard", "Bridge", "Brook", "Canyon", "Circle", "Court",
	"Cove", "Creek", "Crescent", "Crossing", "Drive", "Estates", "Extension", "Falls",
	"Ferry", "Fields", "Forest", "Gardens", "Glen", "Green", "Grove", "Harbor",
	"Heights", "Highway", "Hill", "Hollow", "Island", "Junction", "Lake", "Lane",
	"Meadows", "Mill", "Mountain", "Park", "Parkway", "Pass", "Path", "Pines",
	"Place", "Plaza", "Point", "Ridge", "River", "Road", "Route", "Run",
	"Shore", "Springs", "Square", "Station", "Street", "Streets", "Summit", "Terrace",
	"Trail", "Tunnel", "Valley", "View", "Village", "Vista", "Walk", "Way", "Wells",
}

// country junta nome e código alfa-2 (ISO 3166-1) para as duas listas saírem da
// mesma fonte; $randomCountry e $randomCountryCode sorteiam cada um por si, e
// por isso não combinam entre si — como no Postman.
type country struct{ name, code string }

var countries = []country{
	{"Argentina", "AR"}, {"Australia", "AU"}, {"Austria", "AT"}, {"Belgium", "BE"},
	{"Bolivia", "BO"}, {"Brazil", "BR"}, {"Bulgaria", "BG"}, {"Canada", "CA"},
	{"Cape Verde", "CV"}, {"Chile", "CL"}, {"China", "CN"}, {"Colombia", "CO"},
	{"Costa Rica", "CR"}, {"Croatia", "HR"}, {"Cuba", "CU"}, {"Czech Republic", "CZ"},
	{"Denmark", "DK"}, {"Ecuador", "EC"}, {"Egypt", "EG"}, {"Estonia", "EE"},
	{"Finland", "FI"}, {"France", "FR"}, {"Germany", "DE"}, {"Ghana", "GH"},
	{"Greece", "GR"}, {"Hungary", "HU"}, {"Iceland", "IS"}, {"India", "IN"},
	{"Indonesia", "ID"}, {"Ireland", "IE"}, {"Israel", "IL"}, {"Italy", "IT"},
	{"Jamaica", "JM"}, {"Japan", "JP"}, {"Kazakhstan", "KZ"}, {"Kenya", "KE"},
	{"Latvia", "LV"}, {"Lithuania", "LT"}, {"Luxembourg", "LU"}, {"Malaysia", "MY"},
	{"Malta", "MT"}, {"Mexico", "MX"}, {"Morocco", "MA"}, {"Netherlands", "NL"},
	{"New Zealand", "NZ"}, {"Nigeria", "NG"}, {"Norway", "NO"}, {"Pakistan", "PK"},
	{"Panama", "PA"}, {"Paraguay", "PY"}, {"Peru", "PE"}, {"Philippines", "PH"},
	{"Poland", "PL"}, {"Portugal", "PT"}, {"Romania", "RO"}, {"Samoa", "WS"},
	{"Senegal", "SN"}, {"Serbia", "RS"}, {"Singapore", "SG"}, {"Slovakia", "SK"},
	{"Slovenia", "SI"}, {"South Africa", "ZA"}, {"Spain", "ES"}, {"Sweden", "SE"},
	{"Switzerland", "CH"}, {"Thailand", "TH"}, {"Tunisia", "TN"}, {"Turkey", "TR"},
	{"Uganda", "UG"}, {"Ukraine", "UA"}, {"United Kingdom", "GB"},
	{"United States of America", "US"}, {"Uruguay", "UY"}, {"Venezuela", "VE"},
	{"Vietnam", "VN"}, {"Zambia", "ZM"},
}

var (
	countryNames = pluck(countries, func(c country) string { return c.name })
	countryCodes = pluck(countries, func(c country) string { return c.code })
)

// states e counties só alimentam $randomWord, que sorteia também deles.
var states = []string{
	"Alabama", "Alaska", "Arizona", "California", "Colorado", "Florida", "Georgia",
	"Hawaii", "Idaho", "Illinois", "Kansas", "Maine", "Maryland", "Montana",
	"Nevada", "New Jersey", "New York", "North Carolina", "Ohio", "Oregon",
	"South Dakota", "Texas", "Utah", "Vermont", "Virginia", "Washington", "Wyoming",
}

var counties = []string{
	"Avon", "Bedfordshire", "Berkshire", "Borders", "Buckinghamshire", "Cambridgeshire",
	"Cheshire", "Cornwall", "Cumbria", "Derbyshire", "Devon", "Dorset", "Essex",
	"Kent", "Norfolk", "Suffolk", "Surrey",
}

// ---- Imagens ----

// imageBaseURL é a URL que o Postman devolve, sempre a mesma: "aleatória" seria a
// imagem que o serviço entregaria. O serviço saiu do ar, e as URLs ficam aqui
// como estão lá — hoje são só textos com cara de URL.
const imageBaseURL = "http://placeimg.com/640/480"

// ---- Finanças ----

var accountTypes = []string{
	"Checking", "Savings", "Money Market", "Investment",
	"Home Loan", "Credit Card", "Auto Loan", "Personal Loan",
}

var transactionTypes = []string{"deposit", "withdrawal", "payment", "invoice"}

// currency é uma linha da ISO 4217. symbol pode ser vazio (há moeda sem símbolo
// próprio); $randomCurrencySymbol só sorteia entre as que têm.
type currency struct{ code, name, symbol string }

var currencies = []currency{
	{"ARS", "Argentine Peso", "$"}, {"AUD", "Australian Dollar", "$"},
	{"BRL", "Brazilian Real", "R$"}, {"CAD", "Canadian Dollar", "$"},
	{"CDF", "Congolese Franc", ""}, {"CHF", "Swiss Franc", "CHF"},
	{"CLP", "Chilean Peso", "$"}, {"CNY", "Yuan Renminbi", "¥"},
	{"COP", "Colombian Peso", "$"}, {"CZK", "Czech Koruna", "Kč"},
	{"DKK", "Danish Krone", "kr"}, {"EGP", "Egyptian Pound", "£"},
	{"EUR", "Euro", "€"}, {"GBP", "Pound Sterling", "£"},
	{"HKD", "Hong Kong Dollar", "$"}, {"HUF", "Forint", "Ft"},
	{"IDR", "Rupiah", "Rp"}, {"ILS", "New Israeli Sheqel", "₪"},
	{"INR", "Indian Rupee", "₹"}, {"JPY", "Yen", "¥"},
	{"KRW", "Won", "₩"}, {"KZT", "Tenge", "₸"},
	{"MXN", "Mexican Peso", "$"}, {"MYR", "Malaysian Ringgit", "RM"},
	{"NGN", "Naira", "₦"}, {"NOK", "Norwegian Krone", "kr"},
	{"NZD", "New Zealand Dollar", "$"}, {"PEN", "Nuevo Sol", "S/."},
	{"PHP", "Philippine Peso", "₱"}, {"PLN", "Zloty", "zł"},
	{"SEK", "Swedish Krona", "kr"}, {"SGD", "Singapore Dollar", "$"},
	{"THB", "Baht", "฿"}, {"TRY", "Turkish Lira", "₺"},
	{"UAH", "Hryvnia", "₴"}, {"USD", "US Dollar", "$"},
	{"UYU", "Peso Uruguayo", "$U"}, {"VND", "Dong", "₫"},
	{"XPF", "CFP Franc", ""}, {"ZAR", "Rand", "R"},
}

var (
	currencyCodes   = pluck(currencies, func(c currency) string { return c.code })
	currencyNames   = pluck(currencies, func(c currency) string { return c.name })
	currencySymbols = nonEmpty(pluck(currencies, func(c currency) string { return c.symbol }))
)

// ibanFormat descreve o BBAN de um país na notação do registro de IBAN: 'a' é
// letra maiúscula, 'n' é dígito e 'c' é letra ou dígito. Uma dúzia de países
// basta para a forma do valor, e a lista cobre do IBAN mais curto (Noruega, 15)
// ao mais longo (Malta, 31).
type ibanFormat struct{ country, bban string }

var ibanFormats = []ibanFormat{
	{"BE", "nnnnnnnnnnnn"},                // 16
	{"BR", "nnnnnnnnnnnnnnnnnnnnnnnac"},   // 29
	{"CH", "nnnnncccccccccccc"},           // 21
	{"DE", "nnnnnnnnnnnnnnnnnn"},          // 22
	{"ES", "nnnnnnnnnnnnnnnnnnnn"},        // 24
	{"FR", "nnnnnnnnnncccccccccccnn"},     // 27
	{"GB", "aaaannnnnnnnnnnnnn"},          // 22
	{"IT", "annnnnnnnnncccccccccccc"},     // 27
	{"MT", "aaaannnnncccccccccccccccccc"}, // 31
	{"NL", "aaaannnnnnnnnn"},              // 18
	{"NO", "nnnnnnnnnnn"},                 // 15
	{"PT", "nnnnnnnnnnnnnnnnnnnnn"},       // 25
}

// ---- Negócios ----

var companySuffixes = []string{"Inc", "and Sons", "LLC", "Group"}

var bsVerbs = []string{
	"implement", "utilize", "integrate", "streamline", "optimize", "evolve", "transform",
	"embrace", "enable", "orchestrate", "leverage", "reinvent", "aggregate", "architect",
	"enhance", "incentivize", "empower", "monetize", "harness", "facilitate", "synergize",
	"deploy", "benchmark", "expedite", "visualize", "repurpose", "innovate", "scale",
	"e-enable", "iterate", "cultivate", "redefine",
}

var bsAdjectives = []string{
	"value-added", "vertical", "proactive", "robust", "revolutionary", "scalable",
	"leading-edge", "innovative", "intuitive", "strategic", "mission-critical", "one-to-one",
	"end-to-end", "global", "granular", "frictionless", "virtual", "viral", "dynamic",
	"best-of-breed", "web-enabled", "interactive", "real-time", "efficient", "distributed",
	"seamless", "extensible", "world-class", "open-source", "cross-platform", "cross-media",
	"integrated", "wireless", "transparent", "next-generation", "user-centric",
	"collaborative", "holistic", "sticky",
}

var bsNouns = []string{
	"synergies", "paradigms", "markets", "partnerships", "infrastructures", "platforms",
	"initiatives", "channels", "communities", "solutions", "portals", "niches",
	"technologies", "content", "networks", "architectures", "interfaces", "systems",
	"models", "deliverables", "users", "schemas", "applications", "metrics",
	"functionalities", "experiences", "methodologies", "relationships", "supply-chains",
	"web services",
}

// ---- Slogans ----

var catchPhraseAdjectives = []string{
	"Adaptive", "Advanced", "Automated", "Balanced", "Centralized", "Compatible",
	"Configurable", "Cross-platform", "Customizable", "Decentralized", "Digitized",
	"Distributed", "Enhanced", "Ergonomic", "Expanded", "Extended", "Focused",
	"Fundamental", "Future-proofed", "Horizontal", "Innovative", "Integrated", "Intuitive",
	"Managed", "Monitored", "Networked", "Open-source", "Optimized", "Organic",
	"Persistent", "Proactive", "Programmable", "Progressive", "Reactive", "Robust",
	"Seamless", "Self-enabling", "Streamlined", "Synchronised", "Universal", "Upgradable",
	"User-friendly", "Versatile", "Virtual", "Visionary",
}

var catchPhraseDescriptors = []string{
	"24/7", "asynchronous", "bandwidth-monitored", "bi-directional", "client-server",
	"coherent", "composite", "context-sensitive", "dedicated", "demand-driven", "discrete",
	"dynamic", "explicit", "fault-tolerant", "global", "heuristic", "high-level", "holistic",
	"hybrid", "incremental", "interactive", "intermediate", "leading edge", "local",
	"logistical", "methodical", "mission-critical", "mobile", "modular", "multimedia",
	"national", "neutral", "next generation", "object-oriented", "optimal", "real-time",
	"regional", "responsive", "scalable", "secondary", "stable", "static", "systematic",
	"tangible", "uniform", "value-added", "well-modulated", "zero tolerance",
}

var catchPhraseNouns = []string{
	"ability", "access", "adapter", "algorithm", "alliance", "analyzer", "application",
	"approach", "architecture", "archive", "array", "benchmark", "capability", "capacity",
	"challenge", "circuit", "collaboration", "concept", "core", "database", "definition",
	"emulation", "encryption", "firmware", "flexibility", "forecast", "framework",
	"function", "hardware", "hierarchy", "hub", "implementation", "infrastructure",
	"initiative", "installation", "interface", "intranet", "knowledge base", "matrix",
	"methodology", "middleware", "migration", "model", "monitoring", "open architecture",
	"paradigm", "policy", "portal", "product", "protocol", "software", "solution",
	"strategy", "structure", "support", "synergy", "throughput", "toolset", "website",
	"workforce",
}

// ---- Bancos de dados ----

var dbColumns = []string{ // 14
	"id", "title", "name", "email", "phone", "token", "group", "category",
	"password", "comment", "avatar", "status", "createdAt", "updatedAt",
}

var dbTypes = []string{ // 24
	"int", "varchar", "text", "date", "datetime", "tinyint", "time", "timestamp",
	"smallint", "mediumint", "bigint", "decimal", "float", "double", "real", "bit",
	"boolean", "serial", "blob", "binary", "enum", "set", "geometry", "point",
}

var dbCollations = []string{ // 7
	"utf8_unicode_ci", "utf8_general_ci", "utf8_bin", "ascii_bin",
	"ascii_general_ci", "cp1250_bin", "cp1250_general_ci",
}

var dbEngines = []string{"InnoDB", "MyISAM", "MEMORY", "CSV", "BLACKHOLE", "ARCHIVE"} // 6

// ---- Datas ----

var weekdays = []string{
	"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday",
}

var months = []string{
	"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

// ---- Arquivos ----

// mimeType é uma linha do registro de tipos de mídia: o tipo e as extensões
// que o indicam. Há tipo sem extensão nenhuma (multipart/form-data), que ainda
// assim conta para $randomMimeType e para as categorias de $randomFileType.
type mimeType struct {
	name string
	exts []string
}

var mimeTypes = []mimeType{
	{"application/epub+zip", []string{"epub"}},
	{"application/gzip", []string{"gz"}},
	{"application/java-archive", []string{"jar", "war", "ear"}},
	{"application/javascript", []string{"js", "mjs"}},
	{"application/json", []string{"json", "map"}},
	{"application/msword", []string{"doc", "dot"}},
	{"application/octet-stream", []string{"bin", "dmg", "iso", "img", "msi", "deb", "exe", "dll"}},
	{"application/pdf", []string{"pdf"}},
	{"application/rtf", []string{"rtf"}},
	{"application/sql", []string{"sql"}},
	{"application/vnd.framemaker", []string{"fm", "frame", "maker", "book"}},
	{"application/vnd.ms-excel", []string{"xls", "xlm", "xla", "xlc", "xlt", "xlw"}},
	{"application/vnd.ms-powerpoint", []string{"ppt", "pps", "pot"}},
	{"application/wasm", []string{"wasm"}},
	{"application/x-7z-compressed", []string{"7z"}},
	{"application/x-cpio", []string{"cpio"}},
	{"application/x-font-otf", []string{"otf"}},
	{"application/x-sh", []string{"sh"}},
	{"application/x-tar", []string{"tar"}},
	{"application/xml", []string{"xml", "xsl", "xsd", "rng"}},
	{"application/zip", []string{"zip"}},
	{"audio/midi", []string{"mid", "midi", "kar", "rmi"}},
	{"audio/mp4", []string{"m4a", "mp4a"}},
	{"audio/mpeg", []string{"mpga", "mp2", "mp2a", "mp3", "m2a", "m3a"}},
	{"audio/ogg", []string{"oga", "ogg", "spx"}},
	{"audio/wav", []string{"wav"}},
	{"audio/webm", []string{"weba"}},
	{"audio/x-aac", []string{"aac"}},
	{"audio/x-flac", []string{"flac"}},
	{"chemical/x-cdx", []string{"cdx"}},
	{"chemical/x-cif", []string{"cif"}},
	{"chemical/x-xyz", []string{"xyz"}},
	{"font/collection", []string{"ttc"}},
	{"font/ttf", []string{"ttf"}},
	{"font/woff", []string{"woff"}},
	{"font/woff2", []string{"woff2"}},
	{"image/bmp", []string{"bmp"}},
	{"image/gif", []string{"gif"}},
	{"image/jpeg", []string{"jpeg", "jpg", "jpe"}},
	{"image/png", []string{"png"}},
	{"image/svg+xml", []string{"svg", "svgz"}},
	{"image/tiff", []string{"tiff", "tif"}},
	{"image/vnd.dxf", []string{"dxf"}},
	{"image/webp", []string{"webp"}},
	{"image/x-icon", []string{"ico"}},
	{"message/rfc822", []string{"eml", "mime"}},
	{"model/gltf+json", []string{"gltf"}},
	{"model/gltf-binary", []string{"glb"}},
	{"model/iges", []string{"igs", "iges"}},
	{"model/mesh", []string{"msh", "mesh", "silo"}},
	{"model/vrml", []string{"wrl", "vrml"}},
	{"multipart/form-data", nil},
	{"multipart/mixed", nil},
	{"text/calendar", []string{"ics", "ifb"}},
	{"text/css", []string{"css"}},
	{"text/csv", []string{"csv"}},
	{"text/html", []string{"html", "htm"}},
	{"text/markdown", []string{"md", "markdown"}},
	{"text/plain", []string{"txt", "text", "conf", "def", "list", "log", "in"}},
	{"text/x-c", []string{"c", "cc", "cxx", "cpp", "h", "hh", "dic"}},
	{"text/x-java-source", []string{"java"}},
	{"text/yaml", []string{"yaml", "yml"}},
	{"video/3gpp", []string{"3gp", "3gpp"}},
	{"video/mp4", []string{"mp4", "mp4v", "mpg4"}},
	{"video/mpeg", []string{"mpeg", "mpg", "mpe", "m1v", "m2v"}},
	{"video/ogg", []string{"ogv"}},
	{"video/quicktime", []string{"qt", "mov"}},
	{"video/webm", []string{"webm"}},
	{"video/x-matroska", []string{"mkv", "mk3d", "mks"}},
	{"video/x-msvideo", []string{"avi"}},
	{"x-conference/x-cooltalk", []string{"ice"}},
	{"x-shader/x-fragment", nil},
	{"x-shader/x-vertex", nil},
}

// O que os geradores sorteiam sai do registro acima, e não de listas à parte,
// para que extensão, tipo e categoria nunca se contradigam.
var (
	mimeNames      = pluck(mimeTypes, func(t mimeType) string { return t.name })
	mimeExts       = allExts(mimeTypes)
	mimeCategories = categoriesOf(mimeTypes)
	extsByMIME     = extsByType(mimeTypes)
)

// commonCategories é a lista de $randomCommonFileType.
var commonCategories = []string{"video", "audio", "image", "text", "application"}

// commonTypes são os nove tipos de que $randomCommonFileExt sorteia antes de
// escolher uma das extensões do sorteado. Todos têm de estar em mimeTypes.
var commonTypes = []string{
	"application/pdf", "audio/mpeg", "audio/wav", "image/png", "image/jpeg",
	"image/gif", "video/mp4", "video/mpeg", "text/html",
}

var directories = []string{ // 60 — esta lista é do próprio Postman
	"/Applications", "/bin", "/boot", "/boot/defaults", "/dev", "/etc",
	"/etc/defaults", "/etc/mail", "/etc/namedb", "/etc/periodic", "/etc/ppp", "/home",
	"/home/user", "/home/user/dir", "/lib", "/Library", "/lost+found", "/media",
	"/mnt", "/net", "/Network", "/opt", "/opt/bin", "/opt/include",
	"/opt/lib", "/opt/sbin", "/opt/share", "/private", "/private/tmp", "/private/var",
	"/proc", "/rescue", "/root", "/sbin", "/selinux", "/srv",
	"/sys", "/System", "/tmp", "/Users", "/usr", "/usr/X11R6",
	"/usr/bin", "/usr/include", "/usr/lib", "/usr/libdata", "/usr/libexec", "/usr/local/bin",
	"/usr/local/src", "/usr/obj", "/usr/ports", "/usr/sbin", "/usr/share", "/usr/src",
	"/var", "/var/log", "/var/mail", "/var/spool", "/var/tmp", "/var/yp",
}

// ---- Lojas ----

var productAdjectives = []string{ // 17
	"Small", "Ergonomic", "Rustic", "Intelligent", "Gorgeous", "Incredible", "Fantastic",
	"Practical", "Sleek", "Awesome", "Generic", "Handcrafted", "Handmade", "Licensed",
	"Refined", "Unbranded", "Tasty",
}

var productMaterials = []string{ // 11
	"Steel", "Wooden", "Concrete", "Plastic", "Cotton", "Granite",
	"Rubber", "Metal", "Soft", "Fresh", "Frozen",
}

var products = []string{ // 24
	"Chair", "Car", "Computer", "Keyboard", "Mouse", "Bike", "Ball", "Gloves",
	"Pants", "Shirt", "Table", "Shoes", "Hat", "Towels", "Soap", "Tuna",
	"Chicken", "Fish", "Cheese", "Bacon", "Pizza", "Salad", "Sausages", "Chips",
}

var departments = []string{ // 22
	"Books", "Movies", "Music", "Games", "Electronics", "Computers", "Home", "Garden",
	"Tools", "Grocery", "Health", "Beauty", "Toys", "Kids", "Baby", "Clothing",
	"Shoes", "Jewelery", "Sports", "Outdoors", "Automotive", "Industrial",
}

// ---- Lorem ipsum ----

var lorem = []string{
	"a", "ab", "accusamus", "accusantium", "ad", "adipisci", "alias", "aliquam",
	"aliquid", "amet", "animi", "aperiam", "architecto", "asperiores", "aspernatur",
	"assumenda", "at", "atque", "aut", "autem", "beatae", "blanditiis", "commodi",
	"consectetur", "consequatur", "consequuntur", "corporis", "corrupti", "culpa",
	"cum", "cumque", "cupiditate", "debitis", "delectus", "deleniti", "deserunt",
	"dicta", "dignissimos", "distinctio", "dolor", "dolore", "dolorem", "doloremque",
	"dolores", "doloribus", "dolorum", "ducimus", "ea", "eaque", "earum", "eius",
	"eligendi", "enim", "eos", "error", "esse", "est", "et", "eum", "eveniet", "ex",
	"excepturi", "exercitationem", "expedita", "explicabo", "facere", "facilis", "fuga",
	"fugiat", "fugit", "harum", "hic", "id", "illo", "illum", "impedit", "in",
	"incidunt", "inventore", "ipsa", "ipsam", "ipsum", "iste", "itaque", "iure",
	"iusto", "labore", "laboriosam", "laborum", "laudantium", "libero", "magnam",
	"magni", "maiores", "maxime", "minima", "minus", "modi", "molestiae", "molestias",
	"mollitia", "nam", "natus", "necessitatibus", "nemo", "neque", "nesciunt", "nihil",
	"nisi", "nobis", "non", "nostrum", "nulla", "numquam", "occaecati", "odio", "odit",
	"officia", "officiis", "omnis", "optio", "pariatur", "perferendis", "perspiciatis",
	"placeat", "porro", "possimus", "praesentium", "provident", "quae", "quaerat",
	"quam", "quas", "quasi", "qui", "quia", "quibusdam", "quidem", "quis", "quisquam",
	"quo", "quod", "quos", "ratione", "recusandae", "reiciendis", "rem", "repellat",
	"repellendus", "reprehenderit", "repudiandae", "rerum", "saepe", "sapiente", "sed",
	"sequi", "similique", "sint", "sit", "soluta", "sunt", "suscipit", "tempora",
	"tempore", "temporibus", "tenetur", "totam", "ullam", "unde", "ut", "vel", "velit",
	"veniam", "veritatis", "vero", "vitae", "voluptas", "voluptate", "voluptatem",
	"voluptates", "voluptatibus", "voluptatum",
}

// ---- Derivações ----

// pluck tira um campo de cada linha de uma tabela.
func pluck[T any](table []T, field func(T) string) []string {
	out := make([]string, len(table))
	for i, row := range table {
		out[i] = field(row)
	}
	return out
}

// nonEmpty descarta as entradas vazias de uma lista.
func nonEmpty(list []string) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// allExts junta as extensões de todos os tipos, que é de onde
// $randomFileExt sorteia: um tipo com mais extensões pesa mais, como no
// registro original.
func allExts(types []mimeType) []string {
	var out []string
	for _, t := range types {
		out = append(out, t.exts...)
	}
	return out
}

// categoriesOf lista, sem repetir e na ordem em que aparecem no registro, a
// parte do tipo que vem antes da barra.
func categoriesOf(types []mimeType) []string {
	var out []string
	for _, t := range types {
		category, _, _ := strings.Cut(t.name, "/")
		if !slices.Contains(out, category) {
			out = append(out, category)
		}
	}
	return out
}

// extsByType indexa o registro pelo nome do tipo.
func extsByType(types []mimeType) map[string][]string {
	out := make(map[string][]string, len(types))
	for _, t := range types {
		out[t.name] = t.exts
	}
	return out
}
