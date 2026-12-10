// Every function here but the last is never called.
export const braces = (a, b) => {
  if (a) { return b; }
  return a;
};
export const nextLine = (a, b) =>
  a ? b : a;
export const spread = (
  a,
  b,
) => a + b;
export const table = {
  method(a) {
    return a;
  },
  prop: function (a) {
    return a;
  },
  404: () => 'not found',
};
export const expr = function (a) {
  return a;
};
export class Fields {
  static held = (a) => {
    return a;
  };
}
// This one is called; the function it hands on is not.
export const outer = (list) => {
  return list.map((x) => {
    return x;
  });
};
