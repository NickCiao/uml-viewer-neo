// The report has no line for where this function starts. It is called; the
// function inside it never is.
/* node:coverage ignore next */
export function unseenHead(list) {
  const never = () => {
    return 1;
  };
  return list.length;
}
// The first of these is never called. The second starts on the line the
// first ends on, and is.
export const pair = {
  first() {
    return 1;
  }, second() {
    return 2;
  },
};
