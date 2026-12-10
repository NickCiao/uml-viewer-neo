import test from 'node:test';
import assert from 'node:assert';
import { unseenHead, pair } from './heads.js';
test('heads', () => { assert.equal(unseenHead([1]), 1); assert.equal(pair.second(), 2); });
