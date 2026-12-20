import { describe, expect, it } from "vitest";
import { computeFileSha256, IncrementalSha256 } from "./sha256";

describe("IncrementalSha256", () => {
  it("matches FIPS 180-4 test vectors across single and multi-chunk updates", () => {
    const empty = new IncrementalSha256();
    expect(empty.digestHex()).toBe(
      "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
    );

    const abc = new IncrementalSha256();
    abc.update(new TextEncoder().encode("abc"));
    expect(abc.digestHex()).toBe(
      "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
    );

    const longInput =
      "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq";
    const streamed = new IncrementalSha256();
    const bytes = new TextEncoder().encode(longInput);
    for (let i = 0; i < bytes.length; i += 7) {
      streamed.update(bytes.subarray(i, i + 7));
    }
    expect(streamed.digestHex()).toBe(
      "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1",
    );
  });

  it("computes identical digests via computeFileSha256", async () => {
    const blob = new Blob(["abc"]);
    expect(await computeFileSha256(blob)).toBe(
      "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
    );
  });
});
