#!/usr/bin/env python3
"""Sorts the rows of every table of a Windows Installer package by primary key.

    scripts/msi-sort-tables.py <package.msi>             sorts in place
    scripts/msi-sort-tables.py --verifier <package.msi>  only checks (exit 1 when a table is out of order)

Windows Installer expects the rows of a table stored in the order of their
primary key (string columns compare by string index). msibuild (msitools),
which imports the dialogs of build/windows/tables/*.idt, can reuse the index
of a freed string without moving the rows that use it: the table is then out
of order. Wine reads it anyway; Windows refuses to load it ("Error 2229 ...
Could not load table 'Control'", recette of MailStone Signer 1.4.1 on
14/11/2026, the welcome dialog never showed). Sorting keeps every stream at
its size, so the package is rewritten in place.

Needs python3 and olefile (python3-olefile).
"""
import struct
import sys

import olefile

_B64 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._"
_STRING = 0x0800   # column type bits (msidefs.h)
_KEY = 0x2000


def stream_name(entry):
    """Decodes the name of a stream of the package ("!Control" for a table)."""
    out = []
    for ch in entry:
        c = ord(ch)
        if 0x3800 <= c < 0x4800:
            c -= 0x3800
            out.append(_B64[c & 0x3F] + _B64[c >> 6])
        elif 0x4800 <= c < 0x4840:
            out.append(_B64[c - 0x4800])
        elif c == 0x4840:
            out.append("!")
        else:
            out.append(ch)
    return "".join(out)


class Package:
    def __init__(self, path, write=False):
        self.ole = olefile.OleFileIO(path, write_mode=write)
        self.entries = {}
        for e in self.ole.listdir():
            if len(e) == 1:
                self.entries[stream_name(e[0])] = e[0]
        pool = self.read("!_StringPool")
        data = self.read("!_StringData")
        _codepage, flags = struct.unpack("<HH", pool[:4])
        self.string_width = 3 if flags & 0x8000 else 2
        self.strings = [b""]
        pos = 0
        i = 4
        while i < len(pool):
            size, refs = struct.unpack("<HH", pool[i:i + 4])
            i += 4
            if size == 0 and refs != 0:   # a string longer than 64 KiB: its size follows
                size = struct.unpack("<I", pool[i:i + 4])[0]
                i += 4
            self.strings.append(data[pos:pos + size])
            pos += size
        self.columns = {}
        raw = self.read("!_Columns")
        n = len(raw) // (3 * self.string_width + 2) if raw else 0
        w = self.string_width
        cols = [self._column(raw, 0, n, w), self._column(raw, n * w, n, 2),
                self._column(raw, n * (w + 2), n, w), self._column(raw, n * (2 * w + 2), n, 2)]
        for table, number, name, typ in zip(*cols):
            self.columns.setdefault(self.strings[table].decode("latin-1"), []).append(
                (number - 0x8000, self.strings[name].decode("latin-1"), typ - 0x8000))

    @staticmethod
    def _column(raw, offset, n, width):
        return [int.from_bytes(raw[offset + j * width:offset + (j + 1) * width], "little") for j in range(n)]

    def read(self, name):
        return self.ole.openstream(self.entries[name]).read() if name in self.entries else b""

    def widths(self, table):
        return [self.string_width if typ & _STRING else (typ & 0xFF) for _, _, typ in sorted(self.columns[table])]

    def rows(self, table):
        """Rows of table as tuples of stored values, and the number of key columns."""
        widths = self.widths(table)
        raw = self.read("!" + table)
        size = sum(widths)
        n = len(raw) // size if size else 0
        cols, off = [], 0
        for w in widths:
            cols.append(self._column(raw, off, n, w))
            off += n * w
        keys = sum(1 for _, _, typ in self.columns[table] if typ & _KEY)
        return list(zip(*cols)) if cols else [], keys, widths

    def pack(self, rows, widths):
        out = bytearray()
        for k, w in enumerate(widths):
            for r in rows:
                out += r[k].to_bytes(w, "little")
        return bytes(out)


def main(argv):
    check = argv[:1] == ["--verifier"]
    if check:
        argv = argv[1:]
    if len(argv) != 1:
        print(__doc__, file=sys.stderr)
        return 2
    pkg = Package(argv[0], write=not check)
    unsorted = []
    for table in sorted(pkg.columns):
        if table.startswith("_") or "!" + table not in pkg.entries:
            continue
        rows, keys, widths = pkg.rows(table)
        if not keys:
            continue
        ordered = sorted(rows, key=lambda r: r[:keys])
        if ordered == rows:
            continue
        unsorted.append(table)
        if not check:
            pkg.ole.write_stream(pkg.entries["!" + table], pkg.pack(ordered, widths))
    pkg.ole.close()
    if check:
        if unsorted:
            print("tables hors d'ordre : " + ", ".join(unsorted), file=sys.stderr)
            return 1
        print("tables du paquet dans l'ordre de leur clé")
        return 0
    print("tables triées : " + (", ".join(unsorted) if unsorted else "aucune"))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
