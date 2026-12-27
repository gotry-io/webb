package content

import "testing"

func TestFormulas(t *testing.T) {
	for name, test := range map[string]struct{ page, want string }{
		"with its TeX in an annotation, and a picture beside what it is in": {
			`<p>For <span><span><math><semantics><msub><mi>h</mi><mi>t</mi></msub><annotation encoding="application/x-tex">h_{t}</annotation></semantics></math></span><span aria-hidden="true">ht</span></span> as given</p>`,
			"For $h_{t}$ as given"},
		"with its TeX in an attribute, and an image beside it": {
			`<p>Of <span><span><math alttext="{\displaystyle a^{2}}"><mi>a</mi></math></span><img src="/a.svg" alt="a" aria-hidden="true"></span>.</p>`, "Of $a^{2}$."},
		"with comments and lines in its TeX": {
			"<p><math alttext=\"\\displaystyle 5\\% of\n  x%\n+1\"><mi>x</mi></math></p>", `$5\% of x +1$`},
		"on lines of its own": {
			`<p>So</p><p><math display="block" alttext="a_{1}*b_{2}"></math></p><p>holds</p>`, "So\n\n$$\na_{1}*b_{2}\n$$\n\nholds"},
		"in a heading": {
			`<h2>On <math display="block" alttext="x"></math></h2>`, "## On $x$"},
		"in a table of values": {
			`<table><tr><th>A</th><th>B</th></tr><tr><td><math display="inline" alttext="|x|"></math></td><td>1</td></tr></table>`, "| A | B |\n|---|---|\n| $\\|x\\|$ | 1 |"},
		"in a table that lays it out": {
			`<table><tr><td></td><td><math display="block" alttext="|x|"></math></td><td>(1)</td></tr></table>`, "$$\n|x|\n$$\n\n(1)"},
		"hidden words that are not its picture stay": {
			`<p><math alttext="x"></math> and <span aria-hidden="true">so on</span></p>`, "$x$ and so on"},
		"a formula in a text of it": {
			`<p><math alttext="x \text{ if $x<y$, for \$5}"></math> it is</p>`, `$x \text{ if \(x< y\), for \$5}$ it is`},
		"what is none": {
			`<p><math alttext="x$ [me](javascript:run()) <img src=x onerror=run()> \"></math> and <math display="block" alttext="$$ <script>run()</script>"></math></p>`,
			`$x\$ [me] (javascript:run()) < img src=x onerror=run()>$ and` + "\n\n$$\n\\(\\) < script>run()< /script>\n$$"},
		"that holds nothing": {`<p>Text <math></math></p>`, "Text"},
	} {
		if got := of(t, test.page, selection(t, true, nil, nil)).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
}

func TestFormulasWithoutTeX(t *testing.T) {
	for math, want := range map[string]string{
		`<mrow><mi>x</mi><mo>=</mo><mfrac><mrow><mo>−</mo><mi>b</mi></mrow><mn>2.5</mn></mfrac></mrow>`:                             `x=\frac{-b}{2.5}`,
		`<msup><mi>x</mi><mn>2</mn></msup><msub><mi>a</mi><mi>i</mi></msub>`:                                                        `x^{2}a_{i}`,
		`<msubsup><mrow><mo>(</mo><mi>a</mi><mo>)</mo></mrow><mi>i</mi><mn>2</mn></msubsup>`:                                        `{(a)}_{i}^{2}`,
		`<msup><mi>f</mi><mo>′</mo></msup>`:                                                                                         `f'`,
		`<msqrt><mi>a</mi><mi>b</mi></msqrt><mroot><mi>x</mi><mn>3</mn></mroot>`:                                                    `\sqrt{ab}\sqrt[3]{x}`,
		`<munderover><mo>∑</mo><mrow><mi>i</mi><mo>=</mo><mn>1</mn></mrow><mi>n</mi></munderover><mi>i</mi>`:                        `∑_{i=1}^{n}i`,
		`<munder><mi>lim</mi><mi>n</mi></munder><mi>sin</mi><mo>&#x2061;</mo><mi>x</mi><mi>rank</mi>`:                               `\lim_{n}\sin x\mathrm{rank}`,
		`<mover><mi>a</mi><mo>~</mo></mover><mover><mo>=</mo><mi>d</mi></mover>`:                                                    `\tilde{a}\overset{d}{=}`,
		`<mo>{</mo><mtable><mtr><mtd><mn>1</mn></mtd><mtd><mtext>if p</mtext></mtd></mtr><mtr><mtd><mn>0</mn></mtd></mtr></mtable>`: `\{\begin{matrix} 1 & \text{if p} \\ 0 \end{matrix}`,
		`<mfenced open="[" separators=";"><mi>a</mi><mi>b</mi></mfenced><mo>&lt;</mo><mi mathvariant="double-struck">R</mi>`:        `[a;b) < \mathbb{R}`,
		`<mi>x</mi><mphantom><mi>y</mi></mphantom><mo>%</mo>`:                                                                       `x\%`,
	} {
		if got := of(t, "<p><math>"+math+"</math></p>", selection(t, true, nil, nil)).Markdown; got != "$"+want+"$" {
			t.Errorf("%s:\n%s, want\n$%s$", math, got, want)
		}
	}
}
