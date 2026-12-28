package fetch

import "testing"

func TestPlain(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"line ends inside a paragraph are spaces", "<p>It has finally\nbeen released,\r\nwith notes.</p>\n<p>More\nbelow.</p>", "It has finally been released, with notes.\n\nMore below."},
		{"a paragraph that is only opened", "As expected.<p>I would like more.", "As expected.\n\nI would like more."},
		{"plain text keeps its lines", "one\ntwo", "one\n\ntwo"},
		{"code keeps its lines", "<p>Run\nthis:</p><pre><code>make\nmake install</code></pre>", "Run this:\n\nmake\n\nmake install"},
		{"entities and scripts", "<div>Fish &amp; chips<script>alert(1)</script></div>", "Fish & chips"},
		{"a tag that only starts like a paragraph", "<picture>x</picture>\ny", "x\n\ny"},
	} {
		if got := Plain(c.in); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
