import katex from 'katex';
import 'katex/dist/katex.min.css';

export function typeset(formulas) {
  for (const el of [...formulas].slice(0, 64)) {
    if (!el.isConnected) continue;
    katex.render(el.textContent, el, {
      displayMode: el.dataset.formula === 'block', throwOnError: false,
      trust: false, maxExpand: 500, maxSize: 10, errorColor: 'inherit',
    });
  }
}
