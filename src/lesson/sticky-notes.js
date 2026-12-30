// DEsk STICK_RGB and agenda peel (MIT, public/licenses/DEsk-MIT.txt).
export const colours = [
  ['黄色', '#fce066'], ['粉色', '#faadbd'], ['蓝色', '#9ed1f5'],
  ['绿色', '#bae394'], ['橙色', '#fcbd73'], ['紫色', '#ccb8f0'],
];

// Animate the actual paper from the tab, without an opaque flying duplicate.
export function unfoldPaper(from, paper) {
  if (!from?.width || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  const to = paper.getBoundingClientRect();
  if (!to.width || !to.height) return;
  const x = from.x + from.width / 2 - to.x - to.width / 2;
  const y = from.y + from.height / 2 - to.y - to.height / 2;
  paper.animate([
    { transform: `translate(${x}px,${y}px) rotate(-.2rad) scale(${from.width/to.width},${from.height/to.height})`, opacity: .5 },
    { transform: 'none', opacity: 1 },
  ], { duration: 340, easing: 'cubic-bezier(.333,1,.667,1)' });
}

export const pinPage = note => note.placement?.page ?? note.page;
export const paperColour = id => colours[(id - 1) % colours.length][1];
