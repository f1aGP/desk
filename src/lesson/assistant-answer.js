import { Marked } from 'marked';
import DOMPurify from 'dompurify';
import './assistant-answer.css';

// Model output is untrusted. Only our own verified PDF references are interactive.
const escape = text => text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
const markdown = new Marked({
  gfm: true, breaks: true,
  renderer: {
    html: ({ text }) => escape(text),
    image: ({ text }) => escape(text),
    link({ tokens }) { return this.parser.parseInline(tokens); },
  },
  extensions: [{
    name: 'formula', level: 'inline',
    start: text => text.search(/\$|\\[[(]/),
    tokenizer(text) {
      const match = /^(?:\$\$([\s\S]{1,4000}?)\$\$|\\\[([\s\S]{1,4000}?)\\\]|\\\(([^\n]{1,4000}?)\\\)|\$(?!\s)([^$\n]{1,4000}?)\$)/.exec(text);
      if (match) return { type: 'formula', raw: match[0], tex: match.slice(1).find(Boolean), block: !!(match[1] || match[2]) };
    },
    renderer(token) { return `<span data-formula="${token.block ? 'block' : 'inline'}">${escape(token.tex)}</span>`; },
  }],
});

export function assistantAnswer(text, sources = [], citation) {
  const body = document.createElement('div');
  body.className = 'assistant-answer';
  try {
    // Keep unusually long replies readable without feeding an unbounded input to the parser.
    const html = text.length > 50000 ? `<pre>${escape(text)}</pre>` : markdown.parse(text);
    const fragment = DOMPurify.sanitize(html, {
      RETURN_DOM_FRAGMENT: true, ALLOW_DATA_ATTR: false, ALLOW_ARIA_ATTR: false,
      ALLOWED_ATTR: ['data-formula', 'start'],
      ALLOWED_TAGS: 'p br hr h1 h2 h3 h4 h5 h6 ol ul li em strong del blockquote code pre table thead tbody tr th td span'.split(' '),
    });
    body.append(fragment);
  } catch {
    body.textContent = text;
  }
  if (citation && sources.length) {
    const refs = new Map(sources.map(s => [`〔${s.index}〕`, s]));
    const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
    const nodes = [];
    while (walker.nextNode()) {
      const node = walker.currentNode;
      if (node.data.includes('〔') && !node.parentElement.closest('code,pre,[data-formula]')) nodes.push(node);
    }
    for (const node of nodes) node.replaceWith(...node.data.split(/(〔\d+〕)/).map(s => refs.has(s) ? citation(refs.get(s)) : s));
  }
  const formulas = body.querySelectorAll('[data-formula]');
  if (formulas.length) import('./answer-math.js').then(({ typeset }) => typeset(formulas)).catch(() => {}); // Keep TeX when offline.
  return body;
}
