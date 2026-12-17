import assert from 'node:assert/strict';
import fs from 'node:fs';
import {createHash, createPrivateKey, createPublicKey, sign, verify} from 'node:crypto';

const {GEN, REV, PUBLIC_KEY, PRIVATE_KEY} = process.env;
const key = createPrivateKey(PRIVATE_KEY);
const pub = createPublicKey(key);
if (key.asymmetricKeyType !== 'ed25519' ||
    pub.export({format:'der',type:'spki'}).subarray(-32).toString('base64') !== PUBLIC_KEY)
  throw Error('Signing key mismatch');
assert.match(GEN, /^[1-9][0-9]{0,5}$/);
assert.match(REV, /^[0-9a-f]{40}$/);
const archive = 'dist/preview/krasis-wifi-windows-x64.zip';
const size = fs.statSync(archive).size;
assert(size > 0 && size <= 100663296);
const expected = {
  schema: 'krasis.wifi-preview/v1', generation: Number(GEN), revision: REV, platform: 'windows/amd64',
  url: 'https://github.com/0disoft/krasis/releases/download/wifi-g'+GEN+'/krasis-wifi-windows-x64.zip',
  sha256: createHash('sha256').update(fs.readFileSync(archive)).digest('hex'), size,
};

function verified(file) {
  const envelope = JSON.parse(fs.readFileSync(file));
  const data = Buffer.from(envelope.payload, 'base64');
  if (!verify(null, data, pub, Buffer.from(envelope.signature, 'base64'))) throw Error('Invalid preview signature');
  return JSON.parse(data);
}

const old = verified('dist/channel/previous.json');
assert.equal(old.schema, expected.schema);
assert.equal(old.platform, expected.platform);
assert(Number.isSafeInteger(old.generation) && old.generation > 0 && old.generation <= expected.generation);
if (old.generation === expected.generation) assert.deepEqual(old, expected);
const data = Buffer.from(JSON.stringify(expected));
const file = 'dist/channel/latest.json';
fs.writeFileSync(file, JSON.stringify({payload:data.toString('base64'), signature:sign(null,data,key).toString('base64')})+'\n');
assert.deepEqual(verified(file), expected);
