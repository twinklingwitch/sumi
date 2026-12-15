// Package demo provides an in-process imitation of the WaniKani API backed
// by a small, original sample curriculum. It powers `sumi --demo` and the
// integration tests, exercising the exact same code paths as a real account.
//
// All mnemonics and sentences here are written for Sumi; they are not
// WaniKani content.
package demo

type rd struct {
	r   string
	typ string // onyomi | kunyomi | "" for vocabulary
}

type fx struct {
	id       int
	obj      string
	level    int
	chars    string
	meanings []string // first is primary
	aux      []string // whitelisted extra answers
	readings []rd     // vocabulary: all accepted; kanji: see emph
	emph     string   // kanji: accepted reading type
	comps    []int
	similar  []int
	mm, rm   string // meaning / reading mnemonic
	mh, rh   string // hints
	pos      []string
	ctx      [][2]string // ja, en
	image    bool
	slug     string
}

func on(rs ...string) []rd {
	out := make([]rd, len(rs))
	for i, r := range rs {
		out[i] = rd{r, "onyomi"}
	}
	return out
}

func kun(rs ...string) []rd {
	out := make([]rd, len(rs))
	for i, r := range rs {
		out[i] = rd{r, "kunyomi"}
	}
	return out
}

func voc(rs ...string) []rd {
	out := make([]rd, len(rs))
	for i, r := range rs {
		out[i] = rd{r, ""}
	}
	return out
}

func join(a ...[]rd) []rd {
	var out []rd
	for _, x := range a {
		out = append(out, x...)
	}
	return out
}

const (
	rad  = "radical"
	kj   = "kanji"
	vc   = "vocabulary"
	kana = "kana_vocabulary"
)

var fixtures = []fx{
	// ── Radicals ───────────────────────────────────────────────────────
	{id: 1, obj: rad, level: 1, chars: "一", meanings: []string{"Line"},
		mm: "A single flat stroke, like the <radical>line</radical> of the horizon where the earth meets the sky."},
	{id: 2, obj: rad, level: 1, chars: "丨", meanings: []string{"Stick"},
		mm: "One vertical stroke standing upright: a <radical>stick</radical> planted in the ground."},
	{id: 3, obj: rad, level: 1, chars: "口", meanings: []string{"Mouth"},
		mm: "A square opening, wide like a <radical>mouth</radical> caught mid-yawn."},
	{id: 4, obj: rad, level: 1, chars: "人", meanings: []string{"Person"},
		mm: "Two legs striding forward. That's a <radical>person</radical> out for a walk."},
	{id: 5, obj: rad, level: 1, chars: "大", meanings: []string{"Big"},
		mm: "A person stretching their arms as wide as they'll go to show you how <radical>big</radical> the fish was."},
	{id: 6, obj: rad, level: 1, chars: "木", meanings: []string{"Tree"},
		mm: "A trunk, branches reaching up and roots reaching down: a <radical>tree</radical>."},
	{id: 7, obj: rad, level: 1, chars: "", image: true, meanings: []string{"Barb"}, slug: "barb",
		mm: "This little hooked stroke has no character of its own. It's a <radical>barb</radical>, like the tip of a fishing hook."},
	{id: 8, obj: rad, level: 2, chars: "日", meanings: []string{"Sun"},
		mm: "A window with a bar across it, and through the window shines the <radical>sun</radical>."},
	{id: 9, obj: rad, level: 2, chars: "月", meanings: []string{"Moon"},
		mm: "A tall, thin shape with two bars inside, like a crescent <radical>moon</radical> rising slowly."},
	{id: 10, obj: rad, level: 2, chars: "山", meanings: []string{"Mountain"},
		mm: "Three peaks and the tallest in the middle: a <radical>mountain</radical> range."},
	{id: 11, obj: rad, level: 2, chars: "川", meanings: []string{"River"},
		mm: "Three lines of water flowing side by side down a <radical>river</radical>."},
	{id: 12, obj: rad, level: 2, chars: "力", meanings: []string{"Power"},
		mm: "A flexed arm with the bicep bulging. Pure <radical>power</radical>."},
	{id: 13, obj: rad, level: 2, chars: "十", meanings: []string{"Cross"},
		mm: "One line across, one line down: a <radical>cross</radical>."},
	{id: 14, obj: rad, level: 3, chars: "女", meanings: []string{"Woman"},
		mm: "A figure kneeling gracefully, legs crossed: a <radical>woman</radical>."},
	{id: 15, obj: rad, level: 3, chars: "子", meanings: []string{"Child"},
		mm: "A tiny body wrapped in a blanket with its arms out: a <radical>child</radical>."},
	{id: 16, obj: rad, level: 3, chars: "火", meanings: []string{"Fire"},
		mm: "Sparks flying off both sides of a person: they've walked too close to the <radical>fire</radical>."},
	{id: 17, obj: rad, level: 3, chars: "水", meanings: []string{"Water"},
		mm: "A central stream with droplets splashing off each side: <radical>water</radical>."},
	{id: 18, obj: rad, level: 3, chars: "田", meanings: []string{"Rice Paddy"},
		mm: "A field divided into four neat plots, viewed from above: a <radical>rice paddy</radical>."},
	{id: 19, obj: rad, level: 3, chars: "入", meanings: []string{"Enter"},
		mm: "Like a person, but leaning in. They're about to <radical>enter</radical> the room."},
	{id: 20, obj: rad, level: 2, chars: "卜", meanings: []string{"Signpost"},
		mm: "A pole with a little sign sticking out to one side: a <radical>signpost</radical>."},

	// ── Kanji ──────────────────────────────────────────────────────────
	{id: 100, obj: kj, level: 1, chars: "一", meanings: []string{"One"}, comps: []int{1}, emph: "onyomi",
		readings: join(on("いち", "いつ"), kun("ひと")),
		mm:       "A single <radical>line</radical> is the simplest number there is: <kanji>one</kanji>.",
		rm:       "You're number one! You won the race and you <reading>itch</reading> (<ja>いち</ja>) to tell everybody about it.",
		mh:       "Picture holding up a single finger.", rh: "When you're number one, you itch to brag."},
	{id: 101, obj: kj, level: 1, chars: "二", meanings: []string{"Two"}, comps: []int{1}, emph: "onyomi",
		readings: join(on("に"), kun("ふた")),
		mm:       "Two <radical>lines</radical> stacked up make <kanji>two</kanji>.",
		rm:       "Two knees, so the reading is <reading>knee</reading> (<ja>に</ja>)."},
	{id: 102, obj: kj, level: 1, chars: "三", meanings: []string{"Three"}, comps: []int{1}, emph: "onyomi",
		readings: join(on("さん"), kun("み")),
		mm:       "Three <radical>lines</radical>: <kanji>three</kanji>. No surprises here.",
		rm:       "Three wise men walk across the hot <reading>sun</reading> (<ja>さん</ja>)-baked desert."},
	{id: 103, obj: kj, level: 1, chars: "口", meanings: []string{"Mouth"}, comps: []int{3}, emph: "onyomi",
		readings: join(on("こう", "く"), kun("くち")),
		mm:       "The <radical>mouth</radical> radical and the <kanji>mouth</kanji> kanji are the same shape.",
		rm:       "Your mouth is full of <reading>Coke</reading> (<ja>こう</ja>) and it's fizzing everywhere."},
	{id: 104, obj: kj, level: 1, chars: "人", meanings: []string{"Person"}, aux: []string{"People"}, comps: []int{4}, emph: "onyomi", similar: []int{120},
		readings: join(on("じん", "にん"), kun("ひと")),
		mm:       "The <radical>person</radical> radical becomes the <kanji>person</kanji> kanji.",
		rm:       "A person stands in the <reading>gym</reading> (<ja>じん</ja>), lifting weights. Gym, jin.",
		rh:       "Think of the gym, where people go."},
	{id: 105, obj: kj, level: 1, chars: "大", meanings: []string{"Big"}, aux: []string{"Large"}, comps: []int{5}, emph: "onyomi",
		readings: join(on("たい", "だい"), kun("おお")),
		mm:       "A <radical>big</radical> person with arms flung wide is just plain <kanji>big</kanji>.",
		rm:       "The big fish was so big it snapped your fishing line and you had to <reading>tie</reading> (<ja>たい</ja>) a new one."},
	{id: 106, obj: kj, level: 1, chars: "木", meanings: []string{"Tree", "Wood"}, comps: []int{6}, emph: "onyomi",
		readings: join(on("もく", "ぼく"), kun("き")),
		mm:       "The <radical>tree</radical> radical becomes the <kanji>tree</kanji> kanji. Trees also give us wood.",
		rm:       "A tree is covered in <reading>mo</reading>ss and <reading>coo</reading>ing birds: <ja>もく</ja>."},
	{id: 107, obj: kj, level: 2, chars: "日", meanings: []string{"Sun", "Day"}, comps: []int{8}, emph: "onyomi", similar: []int{108, 119},
		readings: join(on("にち", "じつ"), kun("ひ", "か")),
		mm:       "The <radical>sun</radical> comes up once each <kanji>day</kanji>, so this kanji means both <kanji>sun</kanji> and <kanji>day</kanji>.",
		rm:       "The sun is so hot that it burns your <reading>knee</reading> and <reading>cheek</reading>: <ja>にち</ja>."},
	{id: 108, obj: kj, level: 2, chars: "月", meanings: []string{"Moon", "Month"}, comps: []int{9}, emph: "onyomi", similar: []int{107},
		readings: join(on("げつ", "がつ"), kun("つき")),
		mm:       "The <radical>moon</radical> takes about a <kanji>month</kanji> to go through its phases.",
		rm:       "You <reading>get</reading> (<ja>げつ</ja>) a new moon every month."},
	{id: 109, obj: kj, level: 2, chars: "山", meanings: []string{"Mountain"}, comps: []int{10}, emph: "onyomi",
		readings: join(on("さん"), kun("やま")),
		mm:       "The <radical>mountain</radical> radical stands as the <kanji>mountain</kanji> kanji.",
		rm:       "The <reading>sun</reading> (<ja>さん</ja>) sets behind the mountain every evening."},
	{id: 110, obj: kj, level: 2, chars: "川", meanings: []string{"River"}, comps: []int{11}, emph: "kunyomi",
		readings: join(on("せん"), kun("かわ")),
		mm:       "The <radical>river</radical> radical flows on as the <kanji>river</kanji> kanji.",
		rm:       "A <reading>cow</reading> and a <reading>walrus</reading> share the river: <ja>かわ</ja>.",
		rh:       "This one uses the kun'yomi. Picture the cow wading in."},
	{id: 111, obj: kj, level: 2, chars: "力", meanings: []string{"Power", "Strength"}, comps: []int{12}, emph: "onyomi",
		readings: join(on("りょく", "りき"), kun("ちから")),
		mm:       "The <radical>power</radical> radical is the <kanji>power</kanji> kanji: <kanji>strength</kanji>.",
		rm:       "With so much power, you can lift a whole <reading>rhyo-coo</reading> bird: <ja>りょく</ja>."},
	{id: 112, obj: kj, level: 2, chars: "十", meanings: []string{"Ten"}, comps: []int{13}, emph: "onyomi",
		readings: join(on("じゅう"), kun("とお")),
		mm:       "A <radical>cross</radical> looks like the Roman numeral X, which is <kanji>ten</kanji>.",
		rm:       "Ten glasses of <reading>juice</reading> (<ja>じゅう</ja>) lined up on the counter."},
	{id: 113, obj: kj, level: 2, chars: "上", meanings: []string{"Above", "Up"}, comps: []int{20, 1}, emph: "onyomi", similar: []int{114},
		readings: join(on("じょう"), kun("うえ", "あ")),
		mm:       "A <radical>signpost</radical> standing on the <radical>line</radical> of the ground points <kanji>up</kanji>, <kanji>above</kanji> it.",
		rm:       "Look up! <reading>Joe</reading> (<ja>じょう</ja>) is waving from the rooftop."},
	{id: 114, obj: kj, level: 2, chars: "下", meanings: []string{"Below", "Down"}, comps: []int{20, 1}, emph: "onyomi", similar: []int{113},
		readings: join(on("か", "げ"), kun("した", "さ")),
		mm:       "A <radical>signpost</radical> hanging under the <radical>line</radical> points <kanji>down</kanji>, <kanji>below</kanji> it.",
		rm:       "Down below, a <reading>ca</reading>r (<ja>か</ja>) drives through the tunnel."},
	{id: 115, obj: kj, level: 3, chars: "女", meanings: []string{"Woman"}, comps: []int{14}, emph: "onyomi",
		readings: join(on("じょ"), kun("おんな", "め")),
		mm:       "The <radical>woman</radical> radical is the <kanji>woman</kanji> kanji.",
		rm:       "The woman goes for a <reading>jo</reading>g (<ja>じょ</ja>) every morning."},
	{id: 116, obj: kj, level: 3, chars: "子", meanings: []string{"Child"}, comps: []int{15}, emph: "onyomi",
		readings: join(on("し", "す"), kun("こ")),
		mm:       "The <radical>child</radical> radical grows into the <kanji>child</kanji> kanji.",
		rm:       "The child points at the waves and shouts \"<reading>Sea</reading>!\" (<ja>し</ja>)"},
	{id: 117, obj: kj, level: 3, chars: "火", meanings: []string{"Fire"}, comps: []int{16}, emph: "onyomi",
		readings: join(on("か"), kun("ひ")),
		mm:       "The <radical>fire</radical> radical blazes as the <kanji>fire</kanji> kanji.",
		rm:       "A <reading>ca</reading>r (<ja>か</ja>) is on fire! Everybody step back."},
	{id: 118, obj: kj, level: 3, chars: "水", meanings: []string{"Water"}, comps: []int{17}, emph: "onyomi",
		readings: join(on("すい"), kun("みず")),
		mm:       "The <radical>water</radical> radical pours into the <kanji>water</kanji> kanji.",
		rm:       "You jump into the water and <reading>swee</reading>p (<ja>すい</ja>) your arms like a swimmer."},
	{id: 119, obj: kj, level: 3, chars: "田", meanings: []string{"Rice Paddy", "Rice Field"}, aux: []string{"Field"}, comps: []int{18}, emph: "kunyomi", similar: []int{107, 103},
		readings: join(on("でん"), kun("た")),
		mm:       "The <radical>rice paddy</radical> radical is the <kanji>rice paddy</kanji> kanji.",
		rm:       "Farmers in the rice paddy shout \"<reading>Ta</reading>-da!\" (<ja>た</ja>) at harvest time."},
	{id: 120, obj: kj, level: 3, chars: "入", meanings: []string{"Enter"}, aux: []string{"Insert"}, comps: []int{19}, emph: "onyomi", similar: []int{104},
		readings: join(on("にゅう"), kun("はい", "い")),
		mm:       "The <radical>enter</radical> radical leans forward into the <kanji>enter</kanji> kanji.",
		rm:       "You enter the room and everything is <reading>new</reading> (<ja>にゅう</ja>).",
		mh:       "Careful: it looks like <kanji>person</kanji> (人), but leans the other way."},

	// ── Vocabulary ─────────────────────────────────────────────────────
	{id: 1000, obj: vc, level: 1, chars: "一", meanings: []string{"One"}, readings: voc("いち"), comps: []int{100}, pos: []string{"numeral"}},
	{id: 1001, obj: vc, level: 1, chars: "一つ", meanings: []string{"One Thing"}, readings: voc("ひとつ"), comps: []int{100}, pos: []string{"numeral"},
		ctx: [][2]string{{"りんごを一つください。", "One apple, please."}}},
	{id: 1002, obj: vc, level: 1, chars: "二", meanings: []string{"Two"}, readings: voc("に"), comps: []int{101}, pos: []string{"numeral"}},
	{id: 1003, obj: vc, level: 1, chars: "二つ", meanings: []string{"Two Things"}, readings: voc("ふたつ"), comps: []int{101}, pos: []string{"numeral"}},
	{id: 1004, obj: vc, level: 1, chars: "三", meanings: []string{"Three"}, readings: voc("さん"), comps: []int{102}, pos: []string{"numeral"}},
	{id: 1005, obj: vc, level: 1, chars: "三つ", meanings: []string{"Three Things"}, readings: voc("みっつ"), comps: []int{102}, pos: []string{"numeral"}},
	{id: 1006, obj: vc, level: 1, chars: "口", meanings: []string{"Mouth"}, readings: voc("くち"), comps: []int{103}, pos: []string{"noun"},
		ctx: [][2]string{{"口を大きく開けてください。", "Please open your mouth wide."}}},
	{id: 1007, obj: vc, level: 1, chars: "人", meanings: []string{"Person"}, readings: voc("ひと"), comps: []int{104}, pos: []string{"noun"},
		ctx: [][2]string{{"あの人は先生です。", "That person is a teacher."}}},
	{id: 1008, obj: vc, level: 1, chars: "一人", meanings: []string{"Alone", "One Person"}, readings: voc("ひとり"), comps: []int{100, 104}, pos: []string{"noun", "adverb"},
		ctx: [][2]string{{"一人で行きます。", "I'll go alone."}}},
	{id: 1009, obj: vc, level: 1, chars: "二人", meanings: []string{"Two People", "Pair"}, readings: voc("ふたり"), comps: []int{101, 104}, pos: []string{"noun"}},
	{id: 1010, obj: vc, level: 1, chars: "大きい", meanings: []string{"Big", "Large"}, readings: voc("おおきい"), comps: []int{105}, pos: []string{"い adjective"},
		ctx: [][2]string{{"この犬は大きいです。", "This dog is big."}}},
	{id: 1011, obj: vc, level: 1, chars: "木", meanings: []string{"Tree", "Wood"}, readings: voc("き"), comps: []int{106}, pos: []string{"noun"}},
	{id: 1012, obj: vc, level: 1, chars: "大人", meanings: []string{"Adult"}, aux: []string{"Grown Up"}, readings: voc("おとな"), comps: []int{105, 104}, pos: []string{"noun"},
		mm: "A <kanji>big</kanji> <kanji>person</kanji> is an <vocabulary>adult</vocabulary>.",
		rm: "This reading is an exception, so just memorise it: <reading>おとな</reading>. An adult says \"Oh, ta-na!\" when they find the car keys."},
	{id: 1013, obj: vc, level: 2, chars: "日", meanings: []string{"Sun", "Day"}, readings: voc("ひ"), comps: []int{107}, pos: []string{"noun"}},
	{id: 1014, obj: vc, level: 2, chars: "月", meanings: []string{"Moon", "Month"}, readings: voc("つき"), comps: []int{108}, pos: []string{"noun"}},
	{id: 1015, obj: vc, level: 2, chars: "一月", meanings: []string{"January"}, readings: voc("いちがつ"), comps: []int{100, 108}, pos: []string{"noun"},
		ctx: [][2]string{{"一月はとても寒い。", "January is very cold."}}},
	{id: 1016, obj: vc, level: 2, chars: "山", meanings: []string{"Mountain"}, readings: voc("やま"), comps: []int{109}, pos: []string{"noun"},
		ctx: [][2]string{{"山に登りたい。", "I want to climb a mountain."}}},
	{id: 1017, obj: vc, level: 2, chars: "川", meanings: []string{"River"}, readings: voc("かわ"), comps: []int{110}, pos: []string{"noun"},
		ctx: [][2]string{{"川で泳ぎました。", "I swam in the river."}}},
	{id: 1018, obj: vc, level: 2, chars: "力", meanings: []string{"Power", "Strength"}, readings: voc("ちから"), comps: []int{111}, pos: []string{"noun"}},
	{id: 1019, obj: vc, level: 2, chars: "十", meanings: []string{"Ten"}, readings: voc("じゅう"), comps: []int{112}, pos: []string{"numeral"}},
	{id: 1020, obj: vc, level: 2, chars: "上", meanings: []string{"Above", "Up", "Top"}, readings: voc("うえ"), comps: []int{113}, pos: []string{"noun"}},
	{id: 1021, obj: vc, level: 2, chars: "下", meanings: []string{"Below", "Down", "Under"}, readings: voc("した"), comps: []int{114}, pos: []string{"noun"}},
	{id: 1022, obj: vc, level: 2, chars: "人口", meanings: []string{"Population"}, readings: voc("じんこう"), comps: []int{104, 103}, pos: []string{"noun"},
		mm:  "Count every <kanji>person</kanji>'s <kanji>mouth</kanji> to feed and you have the <vocabulary>population</vocabulary>.",
		ctx: [][2]string{{"東京の人口はとても多い。", "Tokyo's population is very large."}}},
	{id: 1023, obj: vc, level: 2, chars: "三日月", meanings: []string{"Crescent Moon"}, readings: voc("みかづき"), comps: []int{102, 107, 108}, pos: []string{"noun"},
		mm: "The <kanji>moon</kanji> on its <kanji>third</kanji> <kanji>day</kanji> is a thin <vocabulary>crescent moon</vocabulary>."},
	{id: 1024, obj: vc, level: 3, chars: "女", meanings: []string{"Woman", "Female"}, readings: voc("おんな"), comps: []int{115}, pos: []string{"noun"}},
	{id: 1025, obj: vc, level: 3, chars: "女の子", meanings: []string{"Girl"}, readings: voc("おんなのこ"), comps: []int{115, 116}, pos: []string{"noun"},
		ctx: [][2]string{{"女の子が笑っている。", "The girl is laughing."}}},
	{id: 1026, obj: vc, level: 3, chars: "子", meanings: []string{"Child"}, readings: voc("こ"), comps: []int{116}, pos: []string{"noun", "suffix"}},
	{id: 1027, obj: vc, level: 3, chars: "火", meanings: []string{"Fire"}, readings: voc("ひ"), comps: []int{117}, pos: []string{"noun"}},
	{id: 1028, obj: vc, level: 3, chars: "火山", meanings: []string{"Volcano"}, readings: voc("かざん"), comps: []int{117, 109}, pos: []string{"noun"},
		mm:  "A <kanji>fire</kanji> <kanji>mountain</kanji> is a <vocabulary>volcano</vocabulary>.",
		ctx: [][2]string{{"富士山は火山です。", "Mt. Fuji is a volcano."}}},
	{id: 1029, obj: vc, level: 3, chars: "水", meanings: []string{"Water"}, readings: voc("みず"), comps: []int{118}, pos: []string{"noun"},
		ctx: [][2]string{{"水をください。", "Water, please."}}},
	{id: 1030, obj: vc, level: 3, chars: "田んぼ", meanings: []string{"Rice Paddy", "Rice Field"}, readings: voc("たんぼ"), comps: []int{119}, pos: []string{"noun"}},
	{id: 1031, obj: vc, level: 3, chars: "入る", meanings: []string{"To Enter"}, aux: []string{"Enter"}, readings: voc("はいる"), comps: []int{120}, pos: []string{"godan verb", "intransitive verb"},
		ctx: [][2]string{{"部屋に入ってください。", "Please come into the room."}}},
	{id: 1032, obj: vc, level: 3, chars: "入口", meanings: []string{"Entrance"}, readings: voc("いりぐち"), comps: []int{120, 103}, pos: []string{"noun"},
		mm:  "The <kanji>mouth</kanji> you <kanji>enter</kanji> a building through is its <vocabulary>entrance</vocabulary>.",
		ctx: [][2]string{{"入口はどこですか。", "Where is the entrance?"}}},
	{id: 1033, obj: vc, level: 3, chars: "上げる", meanings: []string{"To Raise", "To Lift"}, readings: voc("あげる"), comps: []int{113}, pos: []string{"ichidan verb", "transitive verb"}},
	{id: 1034, obj: vc, level: 3, chars: "下げる", meanings: []string{"To Lower"}, readings: voc("さげる"), comps: []int{114}, pos: []string{"ichidan verb", "transitive verb"}},

	// ── Kana-only vocabulary ───────────────────────────────────────────
	{id: 3000, obj: kana, level: 2, chars: "おはよう", meanings: []string{"Good Morning"}, pos: []string{"expression"},
		mm:  "The casual way to say <vocabulary>good morning</vocabulary> to friends and family.",
		ctx: [][2]string{{"おはよう、今日も頑張ろう。", "Good morning, let's do our best today too."}}},
	{id: 3001, obj: kana, level: 3, chars: "ありがとう", meanings: []string{"Thank You", "Thanks"}, pos: []string{"expression"},
		mm:  "The everyday way to say <vocabulary>thank you</vocabulary>.",
		ctx: [][2]string{{"手伝ってくれてありがとう。", "Thanks for helping me."}}},
	{id: 3002, obj: kana, level: 3, chars: "すみません", meanings: []string{"Excuse Me", "Sorry"}, pos: []string{"expression"},
		mm: "Use it to get attention (<vocabulary>excuse me</vocabulary>) or to apologise (<vocabulary>sorry</vocabulary>)."},
}

// barbSVG is an original drawing for the image-only demo radical.
const barbSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="100" height="100">
<path d="M55 10 L55 72 Q55 90 38 88 L30 80" fill="none" stroke="#000" stroke-width="12" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`
