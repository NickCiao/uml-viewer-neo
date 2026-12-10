import test from 'node:test';
import assert from 'node:assert';
import { outer } from './shapes.js';
test('shapes', () => { assert.deepEqual(outer([]), []); });
