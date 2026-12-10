import test from 'node:test';
import assert from 'node:assert';
import { used, multi, obj, K, twice } from './m.js';
test('m', () => { assert.equal(used(1), 2); assert.equal(multi(1), 1); assert.equal(obj.hit(), 1); assert.equal(new K().a(), 1); twice(used); });
