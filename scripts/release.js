// Usage: node scripts/release.js <version>   (run from the project root)
// Replaces CHANGELOG.md with the notes for that version only.
const fs = require("fs");

const FILE = "CHANGELOG.md";
const version = process.argv[2];

if (!version) {
    console.error("Usage: node release.js <version>");
    process.exit(1);
}

// Normalize Windows (CRLF) line endings so the section split works.
const sections = fs.readFileSync(FILE, "utf-8").replace(/\r\n/g, "\n").split("\n\n\n\n");
const section = sections.find((s) => s.split("\n")[0].endsWith(version));

if (section === undefined) {
    console.error(`Failed to find version ${version} in current changelog.`);
    process.exit(1);
}

// Drop the version heading and the line after it.
fs.writeFileSync(FILE, section.split("\n").slice(2).join("\n"));
console.log("New CHANGELOG.md generated.");
