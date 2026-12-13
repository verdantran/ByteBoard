package main

import (
	"strings"
	"unicode"
)

// Apps carry no category of their own, so one is guessed from the words in
// the app's name, summary and description. Words in the name and summary
// count for more than words in the longer description. It is a guess: the
// dashboard labels it as such, and an app that matches nothing is "Other".

// Category ids are stable (the dashboard keys on them); labels are for people.
type category struct {
	ID, Label string
	// Words match whole words. A trailing * matches any word starting with
	// it. A space makes a phrase, matched as consecutive words.
	Words []string
}

const otherCategory = "other"

// Listed in the order ties are broken in: more specific categories first.
var categories = []category{
	{"transport", "Transport", []string{
		"train*", "tube", "tfl", "metro", "subway", "bus", "buses", "tram*", "rail*", "transit", "underground",
		"station*", "departure*", "arrival*", "commute*", "bart", "mta", "muni", "septa", "ferry", "ferries",
		"flight*", "airport*", "airline*", "plane", "planes", "aircraft", "adsb", "traffic", "bike*", "bikeshare", "bay wheels", "cyclist*",
		"scooter*", "uber", "lyft", "parking", "ev", "tesla", "charging", "car", "cars", "vehicle*", "fuel",
		"gas price*", "petrol", "vessel*", "amtrak", "caltrain", "path train",
		"citibike", "divvy", "eta", "stop", "stops", "route*",
	}},
	{"weather", "Weather", []string{
		"weather", "forecast*", "temperature*", "rain*", "snow*", "wind", "winds", "humidity", "uv", "pollen",
		"air quality", "aqi", "pollution", "storm*", "hurricane*", "tornado*", "sunrise", "sunset", "tide*",
		"surf*", "wave*", "barometer", "climate", "precipitation", "metar", "taf", "radar", "earthquake*",
		"avalanche", "ski", "smoke", "wildfire*", "flood*", "thermostat",
	}},
	{"sports", "Sports", []string{
		"sport*", "nfl", "nba", "mlb", "nhl", "mls", "wnba", "ncaa", "epl", "premier league", "football",
		"soccer", "baseball", "basketball", "hockey", "golf*", "tennis", "cricket", "rugby", "f1", "formula 1",
		"formula one", "nascar", "racing", "race", "races", "olympic*", "score*", "standing*", "league*",
		"match*", "fixture*", "game day", "pga", "ufc", "boxing", "cycling", "marathon", "chess",
		"world cup", "tournament*", "playoff*", "bracket*", "ladder", "next game", "skordle",
		"volleyball", "softball", "fastpitch", "slowpitch", "fantasy football", "fpl", "afl", "nrl", "ipl",
		"t20", "atp", "wta",
	}},
	{"finance", "Finance & crypto", []string{
		"stock*", "crypto*", "bitcoin", "btc", "eth", "ethereum", "coin*", "price*", "market*", "ticker*",
		"exchange rate*", "currency", "currencies", "forex", "portfolio", "invest*", "trading", "nasdaq",
		"dow", "s&p", "dollar*", "euro*", "budget*", "bank*", "finance*", "financial", "money", "wallet*",
		"gold", "silver", "metal*", "precious", "inflation", "mortgage", "dividend*", "token*", "nft*", "blockchain", "solana",
		"dogecoin", "revenue", "sales",
	}},
	{"health", "Health & fitness", []string{
		"fitness", "workout*", "exercise*", "step*", "run", "running", "runner*", "strava", "fitbit", "garmin",
		"oura", "whoop", "health*", "sleep*", "heart rate", "calorie*", "weight", "glucose", "diabetes", "cgm",
		"dexcom", "libre", "nightscout", "blood", "meditat*", "breath*", "water intake", "hydrat*", "peloton",
		"medication*", "pill*", "covid*", "vaccine*", "mindful*", "yoga",
	}},
	{"music", "Music & media", []string{
		"music", "song*", "spotify", "sonos", "playlist*", "album*", "artist*", "radio", "podcast*", "playing",
		"now playing", "last.fm", "lastfm", "plex", "jellyfin", "movie*", "film*", "tv", "television", "netflix",
		"youtube", "twitch", "streaming", "tv show*", "showtime*", "now showing", "episode*", "box office", "trakt", "letterboxd", "vinyl",
		"concert*", "band", "lyric*", "books", "goodreads", "reading", "comic*", "anime",
	}},
	{"news", "News & info", []string{
		"news", "headline*", "rss", "feed*", "article*", "reddit", "hacker news", "twitter", "tweet*", "mastodon",
		"bluesky", "social", "follower*", "subscriber*", "quote*", "fact*", "trivia", "word of the day",
		"wikipedia", "joke*", "horoscope*", "zodiac", "bible", "verse*", "scripture", "quran", "prayer*",
		"inspiration*", "motivation*", "affirmation*", "on this day", "history", "election*", "poll*",
		"population", "iss", "space", "nasa", "launch*", "rocket*", "spacex", "astronom*", "planet*",
		"moon", "lunar", "zmanim", "jewish", "hebrew", "islamic", "liturg*", "saint*", "reflection*",
		"vocabulary", "language*", "learn*", "translat*",
	}},
	{"productivity", "Calendar & productivity", []string{
		"calendar*", "event*", "meeting*", "agenda", "schedule*", "todo*", "to-do", "task*", "reminder*",
		"countdown*", "count down", "days until", "timer*", "pomodoro", "focus", "habit*", "goal*",
		"deadline*", "birthday*", "anniversar*", "holiday*", "trash", "bin", "bins", "recycling", "rubbish",
		"refuse", "collection*", "chore*", "package*", "parcel*", "deliver*", "ms teams", "teams status", "notion", "todoist", "trello", "jira", "asana", "github", "gitlab",
		"pull request*", "commit*", "ci", "build*", "deploy*", "pagerduty", "on-call", "oncall", "uptime",
		"status page", "inbox", "email*", "gmail", "slack", "message*", "notification*", "school",
		"lunch menu", "menu", "office", "work", "busy", "free", "availability", "out of office",
	}},
	{"home", "Smart home & tech", []string{
		"home assistant", "homeassistant", "smart home", "iot", "sensor*", "mqtt", "solar", "energy",
		"electric*", "power", "battery", "batteries", "kwh", "octopus", "grid", "carbon", "emission*",
		"enphase", "powerwall", "inverter*", "server*", "network*", "router*", "wifi", "internet",
		"bandwidth", "speedtest", "ping", "pi-hole", "pihole", "adguard", "nas", "plex server", "docker",
		"cpu", "memory", "temperature sensor", "printer*", "3d print*", "octoprint", "camera*", "doorbell",
		"door", "garage", "lock", "light", "lights", "hue", "thermostat", "nest", "ecobee", "api", "webhook*",
		"ip address", "dns", "aws", "cloud", "computer*", "tech*", "code", "coding", "developer*", "website*",
		"visitor*", "analytics", "device*", "app store", "plant*", "garden*", "aquarium",
		"pool", "hot tub", "water level", "meter*",
	}},
	{"art", "Art & animation", []string{
		"art", "artwork", "artist", "animation*", "animated", "animate*", "gif*", "image*", "photo*",
		"picture*", "gallery", "painting*", "museum*", "draw*", "pattern*", "fractal*", "generative",
		"colour*", "color*", "rainbow", "gradient*", "visuali*", "screensaver*", "lava lamp", "fire",
		"fireplace", "fireworks", "matrix", "plasma", "starfield", "stars", "particle*", "wave", "spiral*",
		"kaleidoscope", "mandelbrot", "noise", "glitch", "nyan", "logo*", "flag*", "banner*", "text",
		"message board", "sign", "marquee", "scroll*", "ascii", "cellular", "holiday light*", "decoration*",
	}},
	{"games", "Fun & games", []string{
		"game*", "play", "player*", "pong", "snake", "tetris", "pacman", "pac-man", "arcade", "retro", "8-bit", "8bit",
		"sprite*", "pokemon", "pokémon", "nintendo", "xbox", "playstation", "steam", "minecraft", "fortnite",
		"roblox", "dice", "card*", "puzzle*", "riddle*", "fun", "funny", "silly", "meme*", "cat", "cats",
		"dog", "dogs", "pet*", "emoji*", "magic 8", "8 ball", "fortune*", "random", "pixel art", "cute",
		"character*", "simulat*", "conway", "life", "automat*", "xkcd", "wordle", "crossword", "sudoku",
		"lottery", "powerball", "bingo",
	}},
	{"clocks", "Clocks & time", []string{
		"clock*", "time", "timezone*", "time zone*", "analog*", "digital", "binary", "nixie", "nixel",
		"fuzzy", "unix", "epoch", "utc", "gmt", "sidereal", "qlock", "tix", "flip clock", "word clock",
		"year progress", "date progress", "day progress", "progress",
	}},
}

func categoryLabel(id string) string {
	for _, c := range categories {
		if c.ID == id {
			return c.Label
		}
	}
	return "Other"
}

// words lowercases text and splits it into words, keeping characters that
// appear inside the keywords (digits, &, ., -).
func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '&' || r == '.' || r == '-')
	})
}

// countMatches counts how many times a keyword (word, prefix* or phrase)
// appears in ws.
func countMatches(ws []string, kw string) int {
	parts := strings.Fields(kw)
	n := 0
	for i := 0; i+len(parts) <= len(ws); i++ {
		ok := true
		for j, p := range parts {
			w := strings.Trim(ws[i+j], ".-")
			if pre, star := strings.CutSuffix(p, "*"); star {
				ok = strings.HasPrefix(w, pre)
			} else {
				ok = w == p
			}
			if !ok {
				break
			}
		}
		if ok {
			n++
		}
	}
	return n
}

// categorize guesses an app's category. The name and summary say what the
// app is; the description often mentions other things in passing, so its
// words count for less and only once each.
func categorize(name, summary, desc string) string {
	head := words(name + " " + summary)
	body := words(desc)
	best, bestScore := otherCategory, 0
	for _, c := range categories {
		score := 0
		for _, kw := range c.Words {
			score += 3 * countMatches(head, kw)
			if countMatches(body, kw) > 0 {
				score++
			}
		}
		if score > bestScore {
			best, bestScore = c.ID, score
		}
	}
	return best
}
