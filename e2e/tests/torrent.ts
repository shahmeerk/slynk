import { Buffer } from "node:buffer";
import { createHash } from "node:crypto";

type Bval = number | Buffer | string | Bval[] | { [k: string]: Bval };

/** Minimal bencoder (dictionary keys sorted bytewise, as the spec requires). */
export function bencode(v: Bval): Buffer {
  if (typeof v === "number") return Buffer.from(`i${v}e`);
  if (typeof v === "string") v = Buffer.from(v);
  if (Buffer.isBuffer(v)) return Buffer.concat([Buffer.from(`${v.length}:`), v]);
  if (Array.isArray(v)) return Buffer.concat([Buffer.from("l"), ...v.map(bencode), Buffer.from("e")]);
  const keys = Object.keys(v).sort((a, b) => Buffer.compare(Buffer.from(a), Buffer.from(b)));
  return Buffer.concat([Buffer.from("d"), ...keys.flatMap((k) => [bencode(k), bencode(v[k])]), Buffer.from("e")]);
}

export type TFile = { path: string[]; data: Buffer };
export const PIECE = 16384;

/**
 * Builds a tracker-less .torrent. A single file becomes a single-file torrent named `name`;
 * several files become a multi-file torrent inside a folder called `name`.
 */
export function makeTorrent(name: string, files: TFile[]): Buffer {
  const all = Buffer.concat(files.map((f) => f.data));
  const pieces: Buffer[] = [];
  for (let i = 0; i < all.length; i += PIECE)
    pieces.push(
      createHash("sha1")
        .update(all.subarray(i, i + PIECE))
        .digest(),
    );
  const info: Record<string, Bval> = { name, "piece length": PIECE, pieces: Buffer.concat(pieces) };
  if (files.length === 1 && files[0].path.length === 0) info.length = files[0].data.length;
  else info.files = files.map((f) => ({ length: f.data.length, path: f.path }));
  return bencode({ info, "created by": "slynk-e2e" });
}
