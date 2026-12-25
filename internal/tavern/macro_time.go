package tavern

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type macroClock struct {
	now     time.Time
	chinese bool
}

var (
	macroTimeOffset   = regexp.MustCompile(`^UTC([+-]\d+)$`)
	macroDateAliases  = regexp.MustCompile(`\[[^\[]*\]|\\?(?:LTS|LT|L{1,4}|l{1,4})`)
	macroDateTokens   = regexp.MustCompile(`\[[^\[]*\]|\\?(?:[Hh]mm(?:ss)?|Mo|M{1,4}|Do|DDDo|D{1,4}|d{2,4}|do?|w[o|w]?|W[o|W]?|Qo?|N{1,5}|Y{4,6}|YY?|y{2,4}|yo?|gg(?:ggg?)?|GG(?:GGG?)?|e|E|a|A|hh?|HH?|kk?|mm?|ss?|S{1,9}|x|X|zz?|ZZ?|.)`)
	macroEnglishDates = map[string]string{
		"LT": "h:mm A", "LTS": "h:mm:ss A", "L": "MM/DD/YYYY", "LL": "MMMM D, YYYY",
		"LLL": "MMMM D, YYYY h:mm A", "LLLL": "dddd, MMMM D, YYYY h:mm A",
		"l": "M/D/YYYY", "ll": "MMM D, YYYY", "lll": "MMM D, YYYY h:mm A", "llll": "ddd, MMM D, YYYY h:mm A",
	}
	macroChineseDates = map[string]string{
		"LT": "HH:mm", "LTS": "HH:mm:ss", "L": "YYYY/MM/DD", "LL": "YYYY年M月D日",
		"LLL": "YYYY年M月D日Ah点mm分", "LLLL": "YYYY年M月D日ddddAh点mm分",
		"l": "YYYY/M/D", "ll": "YYYY年M月D日", "lll": "YYYY年M月D日 HH:mm", "llll": "YYYY年M月D日dddd HH:mm",
	}
)

func (c macroClock) atOffset(arg string) string {
	match := macroTimeOffset.FindStringSubmatch(arg)
	if match != nil {
		n, err := strconv.Atoi(match[1])
		if err == nil {
			// Moment treats offsets smaller than 16 as hours and others as minutes.
			if n > -16 && n < 16 {
				n *= 60
			}
			c.now = c.now.In(time.FixedZone("", n*60))
		}
	}
	return c.format("LT")
}

// Expand locale shorthands before tokenizing; their last character can
// combine with an adjacent token. Bracket literals survive both passes.
func (c macroClock) format(pattern string) string {
	if pattern == "" {
		pattern = "YYYY-MM-DDTHH:mm:ssZ"
	}
	formats := macroEnglishDates
	if c.chinese {
		formats = macroChineseDates
	}
	pattern = macroDateAliases.ReplaceAllStringFunc(pattern, func(token string) string {
		if replacement := formats[token]; replacement != "" {
			return replacement
		}
		return token
	})
	var result strings.Builder
	for _, token := range macroDateTokens.FindAllString(pattern, -1) {
		switch {
		case len(token) > 1 && token[0] == '[':
			result.WriteString(token[1 : len(token)-1])
		case token[0] == '\\':
			result.WriteString(strings.ReplaceAll(token, "\\", ""))
		default:
			result.WriteString(c.token(token))
		}
	}
	return result.String()
}

func macroPad(n, width int) string {
	if n < 0 {
		return "-" + macroPad(-n, width)
	}
	s := strconv.Itoa(n)
	return strings.Repeat("0", max(0, width-len(s))) + s
}

func (c macroClock) ordinal(n int, unit string) string {
	if c.chinese {
		return strconv.Itoa(n) + map[string]string{"d": "日", "D": "日", "DDD": "日", "M": "月", "w": "周", "W": "周"}[unit]
	}
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}

func (c macroClock) token(token string) string {
	t := c.now
	hour := (t.Hour()+11)%12 + 1
	day := int(t.Weekday())
	if token[0] == 'S' {
		return (t.Format(".000")[1:] + "000000")[:len(token)]
	}
	if len(token) > 1 && strings.HasSuffix(token, "o") {
		unit := token[:len(token)-1]
		n, _ := strconv.Atoi(c.token(unit))
		return c.ordinal(n, unit)
	}
	switch token {
	case "Y", "YYYY", "YYYYY", "YYYYYY":
		if token == "YYYYYY" && t.Year() >= 0 || token == "Y" && t.Year() > 9999 {
			return "+" + macroPad(t.Year(), len(token))
		}
		return macroPad(t.Year(), max(len(token), 4))
	case "YY":
		return macroPad(t.Year()%100, 2)
	case "N", "NN", "NNN", "NNNN", "NNNNN":
		if t.Year() >= 1 {
			if token == "NNNN" {
				return "Anno Domini"
			}
			return "AD"
		}
		if token == "NNNN" {
			return "Before Christ"
		}
		return "BC"
	case "y", "yy", "yyy", "yyyy":
		year := t.Year()
		if year < 1 {
			year = 1 - year
		}
		return macroPad(year, len(token))
	case "Q":
		return strconv.Itoa((int(t.Month()) + 2) / 3)
	case "M", "MM":
		return macroPad(int(t.Month()), len(token))
	case "MMM", "MMMM":
		if c.chinese {
			if token == "MMM" {
				return strconv.Itoa(int(t.Month())) + "月"
			}
			return [...]string{"一月", "二月", "三月", "四月", "五月", "六月", "七月", "八月", "九月", "十月", "十一月", "十二月"}[t.Month()-1]
		}
		if token == "MMM" {
			return t.Format("Jan")
		}
		return t.Month().String()
	case "D", "DD":
		return macroPad(t.Day(), len(token))
	case "DDD":
		return strconv.Itoa(t.YearDay())
	case "DDDD":
		return macroPad(t.YearDay(), 3)
	case "d":
		return strconv.Itoa(day)
	case "dd", "ddd", "dddd":
		if c.chinese {
			prefix := map[string]string{"ddd": "周", "dddd": "星期"}[token]
			return prefix + string([]rune("日一二三四五六")[day])
		}
		if token == "dddd" {
			return t.Weekday().String()
		}
		return t.Weekday().String()[:len(token)]
	case "e":
		if c.chinese {
			return strconv.Itoa((day + 6) % 7)
		}
		return strconv.Itoa(day)
	case "E":
		return strconv.Itoa((day+6)%7 + 1)
	case "w", "ww", "W", "WW", "gg", "gggg", "GG", "GGGG":
		year, week := t.ISOWeek()
		if !c.chinese && (token[0] == 'w' || token[0] == 'g') {
			// In English, the Sunday week containing January 1 is week one.
			saturday := t.AddDate(0, 0, 6-day)
			year, week = saturday.Year(), (saturday.YearDay()-1)/7+1
		}
		if token[0] == 'g' || token[0] == 'G' {
			if len(token) == 2 {
				year %= 100
			}
			return macroPad(year, len(token))
		}
		return macroPad(week, len(token))
	case "H", "HH":
		return macroPad(t.Hour(), len(token))
	case "h", "hh":
		return macroPad(hour, len(token))
	case "k", "kk":
		return macroPad((t.Hour()+23)%24+1, len(token))
	case "Hmm", "hmm":
		return c.token(token[:1]) + t.Format("04")
	case "Hmmss", "hmmss":
		return c.token(token[:1]) + t.Format("0405")
	case "m", "mm":
		return macroPad(t.Minute(), len(token))
	case "s", "ss":
		return macroPad(t.Second(), len(token))
	case "A", "a":
		if c.chinese {
			n := t.Hour()*100 + t.Minute()
			switch {
			case n < 600:
				return "凌晨"
			case n < 900:
				return "早上"
			case n < 1130:
				return "上午"
			case n < 1230:
				return "中午"
			case n < 1800:
				return "下午"
			default:
				return "晚上"
			}
		}
		if token == "a" {
			return t.Format("pm")
		}
		return t.Format("PM")
	case "Z":
		return t.Format("-07:00")
	case "ZZ":
		return t.Format("-0700")
	case "z", "zz":
		return ""
	case "X":
		return strconv.FormatInt(t.Unix(), 10)
	case "x":
		return strconv.FormatInt(t.UnixMilli(), 10)
	}
	return token
}

func (c macroClock) difference(left, right string) string {
	parse := func(value string) (time.Time, bool) {
		_, offset := c.now.Zone()
		loc := time.FixedZone("", offset)
		value = strings.Replace(trimWorldSpace(value), " ", "T", 1)
		for _, pattern := range []string{time.RFC3339Nano, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05", "2006-01-02T15:04Z07:00", "2006-01-02T15:04", "2006-01-02", "2006-01", "2006"} {
			if t, err := time.ParseInLocation(pattern, value, loc); err == nil {
				return t, true
			}
		}
		return time.Time{}, false
	}
	a, ok := parse(left)
	b, valid := parse(right)
	if !ok || !valid {
		return "Invalid date"
	}
	return c.relative(a, b, true)
}

func (c macroClock) relative(left, right time.Time, suffix bool) string {
	ms := math.Abs(float64(left.UnixMilli() - right.UnixMilli()))
	text := "a few seconds"
	if c.chinese {
		text = "几秒"
	}
	if math.Round(ms/1000) > 44 {
		for _, u := range []struct {
			size          float64
			max           int
			one, many, zh string
		}{
			{60000, 45, "a minute", "minutes", "分钟"},
			{3600000, 22, "an hour", "hours", "小时"},
			{86400000, 26, "a day", "days", "天"},
			{86400000 * 146097 / 4800, 11, "a month", "months", "个月"},
			{86400000 * 146097 / 400, 0, "a year", "years", "年"},
		} {
			n := max(1, int(math.Round(ms/u.size)))
			if u.max > 0 && n >= u.max {
				continue
			}
			switch {
			case c.chinese:
				text = fmt.Sprintf("%d %s", n, u.zh)
			case n == 1:
				text = u.one
			default:
				text = fmt.Sprintf("%d %s", n, u.many)
			}
			break
		}
	}
	if !suffix {
		return text
	}
	if c.chinese {
		if left.After(right) {
			return text + "后"
		}
		return text + "前"
	}
	if left.After(right) {
		return "in " + text
	}
	return text + " ago"
}
