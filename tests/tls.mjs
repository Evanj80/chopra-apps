import { strict as assert } from "node:assert";

// Check the cleartext TLS ServerHello independently of the UI and Go API.
// RFC 8446 section 4.1.3. Extension 51 = key_share, 43 = supported_versions.
export function checkServerHello(bytes) {
  assert.equal(bytes[0], 22);
  assert.equal(bytes[5], 2);
  let i = 9 + 2 + 32;
  i += 1 + bytes[i] + 2 + 1;
  const end = i + 2 + bytes.readUInt16BE(i);
  const ext = new Map();
  for (i += 2; i < end;) {
    const type = bytes.readUInt16BE(i),
      len = bytes.readUInt16BE(i + 2);
    ext.set(type, bytes.subarray(i + 4, i + 4 + len));
    i += 4 + len;
  }
  assert.equal(ext.get(43).readUInt16BE(), 0x0304);
  assert.equal(ext.get(51).readUInt16BE(), 4588);
  assert.equal(ext.get(51).readUInt16BE(2), 1088 + 32);
}
