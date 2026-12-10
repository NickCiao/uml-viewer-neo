// zoo.js: a page with types on it, for the tests.

// A Go repo as the page sees it: ports declares interfaces, sql implements
// them and has a package below it, plain declares no types.
export const fn = (name, crap) => ({ name, file: 'sql/sql.go', line: 10, exported: true, cc: 2, coverage: 1, crap });
export const zoo = {
  repo: 'zoo', editorPrefix: 'vscode://file/r/', libraries: [], levels: 0, coverageAt: '2026-01-01T00:00:00Z',
  bands: { green: 'at most 8', red: 'over 12' }, folders: { sql: { grade: 'green', stats: { mu: 3, sigma: 1, max: 14 }, functions: 5 } },
  modules: [
    { id: 'zoo/plain', tree: ['plain'], name: 'plain', source: 'plain', grade: 'green', functions: [], uses: [] },
    { id: 'zoo/ports', tree: ['ports'], name: 'ports', source: 'ports', grade: 'green', functions: [], uses: [],
      types: [
        { name: 'Both', interface: true, file: 'ports/ports.go', line: 16, grade: 'green',
          uses: [{ module: 'zoo/ports', type: 'Named', kind: 'inherits' }, { module: 'zoo/ports', type: 'Repo', kind: 'inherits' }] },
        { name: 'Named', interface: true, file: 'ports/ports.go', line: 14, grade: 'green' },
        { name: 'Repo', interface: true, file: 'ports/ports.go', line: 9, grade: 'green' }] },
    { id: 'zoo/sql', tree: ['sql'], name: 'sql', source: 'sql', grade: 'green', stats: { mu: 3, sigma: 1, max: 14 },
      uses: ['zoo/ports'], kinds: { 'zoo/ports': 'implements' },
      functions: [fn('Store.Get', 2), fn('Store.Put', 4), fn('Open', 14), fn('missing.Lost', 2), fn('base.Name', 2)],
      types: [
        { name: 'Store', file: 'sql/sql.go', line: 12, grade: 'green', stats: { mu: 3, sigma: 1, max: 4 },
          // the last three are no arrow: itself, a type sql does not declare, a module not on the page
          uses: [{ module: 'zoo/ports', type: 'Repo', kind: 'implements' }, { module: 'zoo/sql', type: 'base' },
            { module: 'zoo/sql', type: 'Store' }, { module: 'zoo/sql', type: 'Vanished' }, { module: 'zoo/gone', type: 'Lost' }] },
        { name: 'base', file: 'sql/sql.go', line: 8, grade: 'green', stats: { mu: 2, sigma: 0, max: 2 },
          uses: [{ module: 'zoo/ports', type: 'Named', kind: 'implements' }] },
        { name: 'Bare', file: 'sql/bare.go', line: 3, grade: 'green' }],
      funcs: { grade: 'red', stats: { mu: 8, sigma: 6, max: 14 },
        uses: [{ module: 'zoo/sql', type: 'Store' }, { module: 'zoo/ports', type: 'Named' }] } },
    { id: 'zoo/sql/driver', tree: ['sql', 'driver'], name: 'driver', source: 'sql/driver', grade: 'unlit', functions: [], uses: ['zoo/sql'],
      types: [{ name: 'Conn', file: 'sql/driver/conn.go', line: 5, grade: 'unlit', uses: [{ module: 'zoo/sql', type: 'Store' }, { module: 'zoo/sql', type: 'Vanished' }] }] },
  ],
};
