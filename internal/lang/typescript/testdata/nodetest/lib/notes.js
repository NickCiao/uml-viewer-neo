// Two functions alike but for their comments and empty lines. Each is
// called once, and the branch inside it never runs.
export function plain(a) {
  if (a) {
    return 1;
  }
  return 2;
}
export function noted(a) {
  // A comment where the function ran.

  if (a) {
    // And one where it did not.
    return 1;
  }
  /* A comment
     of two lines. */
  return 2; // and one after code
}
