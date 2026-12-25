package tavern

import (
	"strconv"
	"unicode/utf16"
)

func utf16Length(text string) int {
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
}

func (m *macroEval) pick(options []string, offset int) string {
	if m.chatHash == nil {
		value := float64(stStringHash(m.chatID, 0))
		m.chatHash = &value
	}
	if m.contentHash == "" {
		m.contentHash = strconv.FormatInt(stStringHash(m.source, 0), 10)
	}
	seed := worldString(*m.chatHash) + "-" + m.contentHash + "-" + strconv.Itoa(offset)
	if worldTruthy(m.reroll) {
		seed += "-" + worldString(m.reroll)
	}
	chance := pickChance(strconv.FormatInt(stStringHash(seed, 0), 10))
	return options[int(chance*float64(len(options)))]
}

// Adapted from seedrandom 3.0.5 (string seed, default generator).
// Copyright 2019 David Bau.
//
// Permission is hereby granted, free of charge, to any person obtaining
// a copy of this software and associated documentation files (the
// "Software"), to deal in the Software without restriction, including
// without limitation the rights to use, copy, modify, merge, publish,
// distribute, sublicense, and/or sell copies of the Software, and to
// permit persons to whom the Software is furnished to do so, subject to
// the following conditions:
//
// The above copyright notice and this permission notice shall be
// included in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND,
// EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
// MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
// IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY
// CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,
// TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
// SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
func pickChance(seed string) float64 {
	// ST passes the decimal text of a 53-bit value. The seed is always
	// shorter than 256 ASCII bytes, so mixkey leaves each byte unchanged.
	var s [256]byte
	for i := range s {
		s[i] = byte(i)
	}
	var j byte
	for i := range s {
		j += seed[i%len(seed)] + s[i]
		s[i], s[j] = s[j], s[i]
	}
	j = 0
	var i byte
	draw := func() byte {
		i++
		j += s[i]
		s[i], s[j] = s[j], s[i]
		return s[s[i]+s[j]]
	}
	for range 256 {
		draw()
	}
	n, d := 0.0, float64(1<<48)
	for range 6 {
		n = n*256 + float64(draw())
	}
	var x byte
	for n < 1<<52 {
		n = (n + float64(x)) * 256
		d *= 256
		x = draw()
	}
	for n >= 1<<53 {
		n /= 2
		d /= 2
		x >>= 1
	}
	return (n + float64(x)) / d
}
