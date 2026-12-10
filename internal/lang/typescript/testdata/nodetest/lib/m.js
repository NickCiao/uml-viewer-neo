export const used = (x) => x + 1;
export const unused = (x) => x + 2;
export function multi(a) {
  if (a) { return 1; }
  return 2;
}
export function never() {
  return 3;
}
export const obj = { hit: () => 1, miss: () => 2, both() { return 3; } };
export class K { a() { return 1; } b() { return 2; } }
export const twice = (f) => (y) => f(f(y));
