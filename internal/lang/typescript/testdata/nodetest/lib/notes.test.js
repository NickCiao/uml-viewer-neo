import test from 'node:test';
import assert from 'node:assert';
import { plain, noted } from './notes.js';
test('notes', () => { assert.equal(plain(0), 2); assert.equal(noted(0), 2); });
