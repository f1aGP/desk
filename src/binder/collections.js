import slots from './binder-slots.json';

// Display numbers follow the physical shelf; IDs keep existing uploads and notes in place.
export const code = index => String(index + 1).padStart(2, '0');
export const collections = slots.map((slot, index) => ({ ...slot, number: code(index), title: `收藏夹 ${code(index)}` }));
