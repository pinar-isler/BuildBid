import fs from 'node:fs';
import path from 'node:path';

const MAX_TOTAL_RAW_KB = 960; // Adjusted from 870 KB after adding inventory pagination/pre-check, matrix VAT/currency/coverage, and Tapu ownership indicators (922.9 KB raw + ~4% headroom)
const chunksDir = path.join(process.cwd(), '.next', 'static', 'chunks');

if (!fs.existsSync(chunksDir)) {
  console.error('Missing .next/static/chunks directory. Run "npm run build" first.');
  process.exit(1);
}

const files = fs.readdirSync(chunksDir).filter((f) => f.endsWith('.js'));
let totalBytes = 0;
for (const f of files) {
  totalBytes += fs.statSync(path.join(chunksDir, f)).size;
}

const totalKb = totalBytes / 1024;
console.log(
  `Frontend chunk budget check: ${files.length} JS chunks, ${totalKb.toFixed(1)} KB raw (limit ${MAX_TOTAL_RAW_KB} KB)`
);

if (totalKb > MAX_TOTAL_RAW_KB) {
  console.error(`Bundle size exceeded budget: ${totalKb.toFixed(1)} KB > ${MAX_TOTAL_RAW_KB} KB`);
  process.exit(1);
}
