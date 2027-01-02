#!/usr/bin/env python3
"""Shared smart-meter, load-survey, Feeder Master join, and Indian TOD/TOU analytics.

Designed to work with pure Python + openpyxl (plus optional pandas & matplotlib)
so it runs identically on Windows, Linux, and Android (Chaquopy).
"""

from __future__ import annotations

import argparse
import csv
import datetime as dt
import json
import math
import os
import re
import statistics
import sys
from collections import defaultdict
from typing import Any, Dict, List, Optional, Sequence, Tuple

DEFAULT_TOU_SLOTS: List[Dict[str, str]] = [
    {"name": "Peak", "start": "06:00", "end": "10:00"},
    {"name": "Normal", "start": "10:00", "end": "18:00"},
    {"name": "Peak", "start": "18:00", "end": "22:00"},
    {"name": "Off-Peak", "start": "22:00", "end": "06:00"},
]

_EXCEL_ERRORS = {"#NAME?", "#REF!", "#VALUE!", "#N/A", "#DIV/0!", "#NUM!", "#ERROR!"}

_DATETIME_FORMATS = (
    "%d-%b-%Y %H:%M:%S",
    "%d-%b-%Y %H:%M",
    "%d-%B-%Y %H:%M:%S",
    "%d-%B-%Y %H:%M",
    "%Y-%m-%d %H:%M:%S",
    "%Y-%m-%d %H:%M",
    "%Y-%m-%dT%H:%M:%S",
    "%Y-%m-%dT%H:%M",
    "%d-%m-%Y %H:%M:%S",
    "%d-%m-%Y %H:%M",
    "%d/%m/%Y %H:%M:%S",
    "%d/%m/%Y %H:%M",
    "%m/%d/%Y %H:%M:%S",
    "%m/%d/%Y %H:%M",
    "%Y/%m/%d %H:%M:%S",
    "%Y/%m/%d %H:%M",
    "%d-%b-%y %H:%M:%S",
    "%d-%b-%y %H:%M",
    "%Y-%m-%d",
    "%d-%m-%Y",
    "%d/%m/%Y",
    "%d-%b-%Y",
)

_DATE_FORMATS = ("%Y-%m-%d", "%d-%m-%Y", "%d/%m/%Y", "%d-%b-%Y", "%d-%B-%Y")


def clean_col_name(col: Any) -> str:
    text = str(col if col is not None else "").replace("\ufeff", "").replace("\r", " ").replace("\n", " ")
    return re.sub(r"\s+", " ", text).strip()


def dedupe_columns(cols: Sequence[Any]) -> List[str]:
    seen: Dict[str, int] = {}
    out: List[str] = []
    for c in cols:
        name = clean_col_name(c) or "column"
        count = seen.get(name, 0)
        out.append(name if count == 0 else f"{name}_{count + 1}")
        seen[name] = count + 1
    return out


def detect_header_row(rows: Sequence[Sequence[Any]]) -> int:
    """Detect real table header row when exports have metadata banners above the table."""
    if not rows:
        return 0

    def non_empty_count(row: Sequence[Any]) -> int:
        return sum(1 for cell in row if cell is not None and str(cell).strip() != "")

    def string_like_count(row: Sequence[Any]) -> int:
        cnt = 0
        for cell in row:
            if cell is None:
                continue
            s = str(cell).strip()
            if not s:
                continue
            try:
                float(s.replace(",", ""))
            except ValueError:
                cnt += 1
        return cnt

    counts = [non_empty_count(r) for r in rows]
    max_cols = max(counts) if counts else 0
    if max_cols <= 2:
        return 0

    row0_count = counts[0]
    if row0_count >= max(3, int(0.75 * max_cols)) and string_like_count(rows[0]) >= max(1, int(0.5 * row0_count)):
        return 0

    for i, r in enumerate(rows):
        c = counts[i]
        if c < max(3, int(0.6 * max_cols)):
            continue
        str_c = string_like_count(r)
        has_data_below = i + 1 < len(rows) and counts[i + 1] >= max(2, int(0.5 * max_cols))
        if str_c >= max(2, int(0.5 * c)) and (has_data_below or i == len(rows) - 1):
            return i
    return 0


def _to_float(val: Any) -> Optional[float]:
    if val is None or isinstance(val, bool):
        return None
    if isinstance(val, (int, float)):
        return None if (math.isnan(val) or math.isinf(val)) else float(val)
    s = str(val).strip().replace(",", "")
    if not s or s.upper() in ("NAN", "NONE", "NULL", "-") or s in _EXCEL_ERRORS:
        return None
    try:
        num = float(s)
        return None if (math.isnan(num) or math.isinf(num)) else num
    except ValueError:
        return None


def _clean_text(val: Any) -> str:
    if val is None:
        return ""
    s = str(val).strip()
    if s in _EXCEL_ERRORS:
        return ""
    # Normalize float-formatted integer codes like "7146.0" -> "7146"
    if re.fullmatch(r"\d+\.0+", s):
        s = s.split(".")[0]
    return s


def parse_datetime(val: Any) -> Optional[dt.datetime]:
    if val is None or val == "":
        return None
    if isinstance(val, dt.datetime):
        return val.replace(tzinfo=None)
    if isinstance(val, dt.date):
        return dt.datetime(val.year, val.month, val.day)
    if isinstance(val, (int, float)) and 20000 < float(val) < 80000:
        # Excel serial date (1900 epoch)
        return dt.datetime(1899, 12, 30) + dt.timedelta(days=float(val))
    s = re.sub(r"\s+", " ", str(val).strip())
    if not s:
        return None
    # Strip trailing timezone Z or +05:30 if present
    s = re.sub(r"Z$", "", s)
    s = re.sub(r"[+-]\d{2}:\d{2}$", "", s).strip()
    for fmt in _DATETIME_FORMATS:
        try:
            return dt.datetime.strptime(s, fmt)
        except ValueError:
            continue
    if hasattr(dt.datetime, "fromisoformat"):
        try:
            return dt.datetime.fromisoformat(s).replace(tzinfo=None)
        except ValueError:
            pass
    return None


def parse_date_filter(val: Optional[str]) -> Optional[dt.date]:
    if not val:
        return None
    s = str(val).strip()
    if not s:
        return None
    for fmt in _DATE_FORMATS:
        try:
            return dt.datetime.strptime(s, fmt).date()
        except ValueError:
            continue
    parsed = parse_datetime(s)
    return parsed.date() if parsed else None


def _parse_hhmm(text: str) -> int:
    m = re.fullmatch(r"(\d{1,2}):(\d{2})", str(text).strip())
    if not m:
        raise ValueError(f"Invalid HH:MM slot time: {text!r}")
    hh, mm = int(m.group(1)), int(m.group(2))
    if hh == 24 and mm == 0:
        return 1440
    if not (0 <= hh <= 23 and 0 <= mm <= 59):
        raise ValueError(f"Out-of-range HH:MM slot time: {text!r}")
    return hh * 60 + mm


def normalize_tou_slots(slots: Optional[Sequence[Dict[str, str]]]) -> List[Dict[str, str]]:
    if not slots:
        return [dict(s) for s in DEFAULT_TOU_SLOTS]
    cleaned: List[Dict[str, str]] = []
    for s in slots:
        name = str(s.get("name", "")).strip() or "Normal"
        start = str(s.get("start", "")).strip()
        end = str(s.get("end", "")).strip()
        _parse_hhmm(start)
        _parse_hhmm(end)
        cleaned.append({"name": name, "start": start, "end": end})
    return cleaned if cleaned else [dict(s) for s in DEFAULT_TOU_SLOTS]


def load_tou_config(path: str) -> List[Dict[str, str]]:
    if path and os.path.exists(path):
        try:
            with open(path, "r", encoding="utf-8") as fh:
                data = json.load(fh)
            if isinstance(data, dict) and isinstance(data.get("slots"), list):
                return normalize_tou_slots(data["slots"])
            if isinstance(data, list):
                return normalize_tou_slots(data)
        except Exception:
            pass
    return [dict(s) for s in DEFAULT_TOU_SLOTS]


def save_tou_config(path: str, slots: Sequence[Dict[str, str]]) -> List[Dict[str, str]]:
    norm = normalize_tou_slots(slots)
    os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
    with open(path, "w", encoding="utf-8") as fh:
        json.dump({"slots": norm}, fh, indent=2)
    return norm


def assign_tou_slot(ts: dt.datetime, slots: Sequence[Dict[str, str]]) -> str:
    minute = ts.hour * 60 + ts.minute
    for s in slots:
        start_m = _parse_hhmm(s["start"])
        end_m = _parse_hhmm(s["end"])
        if start_m == end_m:
            return s["name"]
        if start_m < end_m:
            if start_m <= minute < end_m:
                return s["name"]
        else:
            # Overnight wrap-around (e.g. 22:00 - 06:00)
            if minute >= start_m or minute < end_m:
                return s["name"]
    return "Normal"


def _extract_banner_metadata(rows: Sequence[Sequence[Any]], header_row: int) -> Dict[str, str]:
    meta: Dict[str, str] = {}
    for row in rows[:header_row]:
        vals = [clean_col_name(c) for c in row if c is not None and clean_col_name(c) != ""]
        if not vals:
            continue
        uniq: List[str] = []
        for v in vals:
            if not uniq or uniq[-1] != v:
                uniq.append(v)
        if len(uniq) == 1 and "Report Title" not in meta:
            meta["Report Title"] = uniq[0]
        elif len(uniq) >= 2:
            meta[uniq[0]] = uniq[1]
    return meta


def read_table_rows(
    path: str,
    sheet_name: Optional[str] = None,
    header_row: Optional[int] = None,
) -> Tuple[List[str], List[Dict[str, Any]], Dict[str, Any]]:
    """Read CSV/TSV/JSON/XLSX with automatic banner-row detection and header cleanup."""
    ext = os.path.splitext(path)[1].lower()
    if ext == ".xls":
        raise ValueError("Legacy binary .xls is not supported in v1.2.0. Please save as .xlsx, .csv, .tsv, or .json.")

    raw_rows: List[List[Any]] = []
    chosen_sheet = ""
    sheets: List[str] = []
    encoding = ""
    sep = ""

    if ext == ".xlsx":
        import openpyxl

        wb = openpyxl.load_workbook(path, read_only=True, data_only=True)
        try:
            sheets = list(wb.sheetnames)
            if sheet_name and sheet_name in sheets:
                chosen_sheet = sheet_name
            else:
                best_score = -1
                chosen_sheet = sheets[0]
                for sn in sheets:
                    ws = wb[sn]
                    sample_rows = [list(r) for _, r in zip(range(30), ws.iter_rows(values_only=True))]
                    ne_rows = sum(1 for r in sample_rows if any(v is not None and str(v).strip() != "" for v in r))
                    width = max((sum(1 for v in r if v is not None and str(v).strip() != "") for r in sample_rows), default=0)
                    score = ne_rows * max(1, width)
                    if score > best_score:
                        best_score = score
                        chosen_sheet = sn
            ws = wb[chosen_sheet]
            raw_rows = [list(r) for r in ws.iter_rows(values_only=True)]
        finally:
            wb.close()
    elif ext == ".json":
        with open(path, "r", encoding="utf-8-sig") as fh:
            text = fh.read().strip()
        parsed: Any
        try:
            parsed = json.loads(text)
        except json.JSONDecodeError:
            parsed = [json.loads(line) for line in text.splitlines() if line.strip()]
        if isinstance(parsed, dict):
            if "records" in parsed and isinstance(parsed["records"], list):
                parsed = parsed["records"]
            elif "data" in parsed and isinstance(parsed["data"], list):
                parsed = parsed["data"]
            else:
                parsed = [parsed]
        if not isinstance(parsed, list):
            raise ValueError("JSON dataset must be a list of objects or JSON lines")
        headers: List[str] = []
        seen_h = set()
        for obj in parsed:
            if isinstance(obj, dict):
                for k in obj.keys():
                    ck = clean_col_name(k)
                    if ck not in seen_h:
                        seen_h.add(ck)
                        headers.append(ck)
        records = []
        for obj in parsed:
            if isinstance(obj, dict):
                rec = {clean_col_name(k): v for k, v in obj.items()}
                records.append({h: rec.get(h, "") for h in headers})
        return headers, records, {"headerRow": 0, "sheetName": "", "sheets": [], "bannerMeta": {}}
    else:
        forced_sep = "\t" if ext == ".tsv" else None
        enc = "latin-1"
        sample = ""
        for candidate in ("utf-8-sig", "utf-8", "cp1252", "latin-1"):
            try:
                with open(path, "r", encoding=candidate, errors="strict", newline="") as fh:
                    sample = fh.read(8192)
                enc = candidate
                break
            except UnicodeDecodeError:
                continue
        else:
            with open(path, "r", encoding="latin-1", errors="replace", newline="") as fh:
                sample = fh.read(8192)
        encoding = enc
        if forced_sep is not None:
            sep = forced_sep
        else:
            try:
                sep = csv.Sniffer().sniff(sample, delimiters=",;\t|").delimiter
            except csv.Error:
                scores = {d: sample.count(d) for d in (",", "\t", ";", "|")}
                best = max(scores, key=scores.get)
                sep = best if scores[best] > 0 else ","
        with open(path, "r", encoding=enc, errors="replace", newline="") as fh:
            raw_rows = list(csv.reader(fh, delimiter=sep))

    # Strip completely empty rows while preserving header detection order
    non_empty_rows = [r for r in raw_rows if any(c is not None and str(c).strip() != "" for c in r)]
    if not non_empty_rows:
        return [], [], {"headerRow": 0, "sheetName": chosen_sheet, "sheets": sheets, "encoding": encoding, "sep": sep, "bannerMeta": {}}

    det_hdr = detect_header_row(non_empty_rows[:30]) if header_row is None else header_row
    # Map non_empty index back to original row index for UI transparency
    non_empty_orig_indices = [idx for idx, r in enumerate(raw_rows) if any(c is not None and str(c).strip() != "" for c in r)]
    orig_hdr_idx = non_empty_orig_indices[det_hdr] if det_hdr < len(non_empty_orig_indices) else 0
    banner_meta = _extract_banner_metadata(non_empty_rows, det_hdr)

    hdr_vals = list(non_empty_rows[det_hdr])
    data_rows = non_empty_rows[det_hdr + 1 :]

    max_len = max([len(hdr_vals)] + [len(r) for r in data_rows[:200]]) if data_rows else len(hdr_vals)
    keep_indices = []
    for i in range(max_len):
        h_empty = i >= len(hdr_vals) or hdr_vals[i] is None or clean_col_name(hdr_vals[i]) == ""
        if not h_empty:
            keep_indices.append(i)
            continue
        if any(i < len(r) and r[i] is not None and str(r[i]).strip() != "" for r in data_rows):
            keep_indices.append(i)

    raw_headers = [hdr_vals[i] if i < len(hdr_vals) else f"column_{i + 1}" for i in keep_indices]
    headers = dedupe_columns(raw_headers)

    records: List[Dict[str, Any]] = []
    for r in data_rows:
        rec: Dict[str, Any] = {}
        has_val = False
        for out_idx, src_idx in enumerate(keep_indices):
            v = r[src_idx] if src_idx < len(r) else None
            if v is not None and str(v).strip() != "":
                has_val = True
            rec[headers[out_idx]] = v
        if has_val:
            records.append(rec)

    meta = {
        "headerRow": orig_hdr_idx,
        "sheetName": chosen_sheet,
        "sheets": sheets,
        "encoding": encoding,
        "sep": sep,
        "bannerMeta": banner_meta,
        "rawPreview": [[("" if c is None else str(c)) for c in r[:20]] for r in non_empty_rows[: min(8, len(non_empty_rows))]],
    }
    return headers, records, meta


def _find_col(
    headers: Sequence[str],
    candidates: Sequence[str],
    override: Optional[str] = None,
    excludes: Sequence[str] = (),
) -> Optional[str]:
    if override and override in headers:
        return override
    norm_map = {clean_col_name(h).lower(): h for h in headers}
    if override:
        ov = clean_col_name(override).lower()
        if ov in norm_map:
            return norm_map[ov]
    # Exact match first
    for cand in candidates:
        cl = cand.lower()
        if cl in norm_map:
            return norm_map[cl]
    # Word-boundary match fallback (prevents "kw" matching "kwh" or "in" matching "region")
    ex_lower = tuple(e.lower() for e in excludes)
    for cand in candidates:
        cl = cand.lower()
        pat = re.compile(r"(?<![a-z0-9])" + re.escape(cl) + r"(?![a-z0-9])")
        for nl, orig in norm_map.items():
            if any(ex in nl for ex in ex_lower):
                continue
            if pat.search(nl):
                return orig
    return None


def detect_columns(headers: Sequence[str], overrides: Optional[Dict[str, str]] = None) -> Dict[str, Optional[str]]:
    ov = overrides or {}
    return {
        "msn": _find_col(headers, ["Msn", "MSN", "Meter serial", "Meter No", "Meter Number"], ov.get("msn")),
        "feeder_code": _find_col(headers, ["Feeder code", "Feeder Code", "FDR Code"], ov.get("feeder_code")),
        "timestamp": _find_col(headers, ["Meter time", "Timestamp", "Date Time", "DateTime", "Reading Time", "Time", "Date"], ov.get("timestamp"), excludes=("mdm", "entry", "download", "upload", "install")),
        "mdm_time": _find_col(headers, ["Mdm entry time", "Entry time", "Upload time"], ov.get("mdm_time")),
        "sample_id": _find_col(headers, ["Sample id", "Sample ID"], ov.get("sample_id")),
        "kwh": _find_col(headers, ["Kwh", "kWh", "Kwh imp", "Active energy", "Energy kWh"], ov.get("kwh"), excludes=("exp", "kvarh", "kvah")),
        "kvah": _find_col(headers, ["Kvah", "kVAh", "Kvah imp", "Apparent energy"], ov.get("kvah"), excludes=("exp", "kvarh")),
        "kwh_exp": _find_col(headers, ["Kwh exp", "kWh export"], ov.get("kwh_exp")),
        "kvah_exp": _find_col(headers, ["Kvah exp", "kVAh export"], ov.get("kvah_exp")),
        "kw": _find_col(headers, ["Kw", "kW", "Active power", "Power kW", "Load kW"], ov.get("kw"), excludes=("kwh", "kvarh", "kva", "exp")),
        "kva": _find_col(headers, ["Kva", "kVA", "Apparent power"], ov.get("kva"), excludes=("kvah", "kvarh", "exp")),
        "vr": _find_col(headers, ["Vr", "V_r", "Voltage R", "R Voltage"], ov.get("vr")),
        "vy": _find_col(headers, ["Vy", "V_y", "Voltage Y", "Y Voltage"], ov.get("vy")),
        "vb": _find_col(headers, ["Vb", "V_b", "Voltage B", "B Voltage"], ov.get("vb")),
        "ir": _find_col(headers, ["Ir", "I_r", "Current R", "R Current"], ov.get("ir")),
        "iy": _find_col(headers, ["Iy", "I_y", "Current Y", "Y Current"], ov.get("iy")),
        "ib": _find_col(headers, ["Ib", "I_b", "Current B", "B Current"], ov.get("ib")),
        "in": _find_col(headers, ["In", "I_n", "Neutral current"], ov.get("in")),
        "kvarh_q1": _find_col(headers, ["Kvarh q1"], ov.get("kvarh_q1")),
        "kvarh_q2": _find_col(headers, ["Kvarh q2"], ov.get("kvarh_q2")),
        "kvarh_q3": _find_col(headers, ["Kvarh q3"], ov.get("kvarh_q3")),
        "kvarh_q4": _find_col(headers, ["Kvarh q4"], ov.get("kvarh_q4")),
    }


def load_feeder_master(path: str) -> Dict[str, Any]:
    """Parse Feeder Master Information file into MSN & Feeder Code lookup tables."""
    headers, rows, meta = read_table_rows(path)
    cols = {
        "region": _find_col(headers, ["Region"]),
        "circle": _find_col(headers, ["Circle"]),
        "division": _find_col(headers, ["Division"]),
        "zone": _find_col(headers, ["Zone"]),
        "ss_code": _find_col(headers, ["Ss code", "Substation code"]),
        "ss_name": _find_col(headers, ["Substation name", "Substation"]),
        "feeder_code": _find_col(headers, ["Feeder code", "Feeder Code"]),
        "feeder_name": _find_col(headers, ["Feeder name", "Feeder Name"]),
        "msn": _find_col(headers, ["Msn", "MSN", "Meter serial"]),
        "make": _find_col(headers, ["Make"]),
        "source": _find_col(headers, ["Source"]),
        "mf": _find_col(headers, ["Mf", "MF", "Multiplying factor"]),
        "i_mf": _find_col(headers, ["Current(i-mf)", "i-mf", "I-MF", "Current MF"]),
        "v_mf": _find_col(headers, ["Voltage(v-mf)", "v-mf", "V-MF", "Voltage MF"]),
        "mect": _find_col(headers, ["Mect"]),
        "mept": _find_col(headers, ["Mept"]),
        "meter_ct": _find_col(headers, ["Meter ct"]),
        "meter_pt": _find_col(headers, ["Meter pt"]),
        "mode": _find_col(headers, ["Mode"]),
        "voltage_level": _find_col(headers, ["Voltage level"]),
        "category": _find_col(headers, ["Feeder type(category)", "Category"]),
        "group": _find_col(headers, ["Feeder sub type(group)", "Group"]),
    }

    feeders: List[Dict[str, Any]] = []
    by_msn: Dict[str, Dict[str, Any]] = {}
    by_feeder_code: Dict[str, List[Dict[str, Any]]] = defaultdict(list)

    for row in rows:
        raw_name = str(row.get(cols["feeder_name"], "") or "").strip() if cols["feeder_name"] else ""
        name_error = raw_name in _EXCEL_ERRORS
        msn = _clean_text(row.get(cols["msn"]) if cols["msn"] else "").upper()
        fcode = _clean_text(row.get(cols["feeder_code"]) if cols["feeder_code"] else "")
        if not msn and not fcode:
            continue
        mf_val = _to_float(row.get(cols["mf"])) if cols["mf"] else None
        imf_val = _to_float(row.get(cols["i_mf"])) if cols["i_mf"] else None
        vmf_val = _to_float(row.get(cols["v_mf"])) if cols["v_mf"] else None
        rec = {
            "feederCode": fcode,
            "feederName": _clean_text(raw_name) or (f"Feeder {fcode}" if fcode else msn),
            "feederNameWarning": "Original feeder name cell had Excel formula error (#NAME?)" if name_error else "",
            "msn": msn,
            "substationCode": _clean_text(row.get(cols["ss_code"]) if cols["ss_code"] else ""),
            "substationName": _clean_text(row.get(cols["ss_name"]) if cols["ss_name"] else ""),
            "region": _clean_text(row.get(cols["region"]) if cols["region"] else ""),
            "circle": _clean_text(row.get(cols["circle"]) if cols["circle"] else ""),
            "division": _clean_text(row.get(cols["division"]) if cols["division"] else ""),
            "zone": _clean_text(row.get(cols["zone"]) if cols["zone"] else ""),
            "make": _clean_text(row.get(cols["make"]) if cols["make"] else ""),
            "source": _clean_text(row.get(cols["source"]) if cols["source"] else ""),
            "mf": mf_val if (mf_val is not None and mf_val > 0) else 1.0,
            "iMf": imf_val if (imf_val is not None and imf_val > 0) else 1.0,
            "vMf": vmf_val if (vmf_val is not None and vmf_val > 0) else 1.0,
            "mect": _clean_text(row.get(cols["mect"]) if cols["mect"] else ""),
            "mept": _clean_text(row.get(cols["mept"]) if cols["mept"] else ""),
            "meterCt": _clean_text(row.get(cols["meter_ct"]) if cols["meter_ct"] else ""),
            "meterPt": _clean_text(row.get(cols["meter_pt"]) if cols["meter_pt"] else ""),
            "mode": _clean_text(row.get(cols["mode"]) if cols["mode"] else ""),
            "voltageLevel": _clean_text(row.get(cols["voltage_level"]) if cols["voltage_level"] else ""),
            "category": _clean_text(row.get(cols["category"]) if cols["category"] else ""),
            "group": _clean_text(row.get(cols["group"]) if cols["group"] else ""),
        }
        feeders.append(rec)
        if msn:
            by_msn[msn] = rec
        if fcode:
            by_feeder_code[fcode.upper()].append(rec)

    return {
        "sourceFile": os.path.basename(path),
        "reportDownloadDateTime": meta.get("bannerMeta", {}).get("Report Download DateTime", ""),
        "officeName": meta.get("bannerMeta", {}).get("Office Name", ""),
        "totalFeeders": len(feeders),
        "feeders": feeders,
        "byMsn": by_msn,
        "byFeederCode": dict(by_feeder_code),
    }


def resolve_feeder(master: Optional[Dict[str, Any]], msn: Optional[str] = None, feeder_code: Optional[str] = None) -> Optional[Dict[str, Any]]:
    if not master:
        return None
    if msn:
        rec = master.get("byMsn", {}).get(msn.strip().upper())
        if rec:
            return rec
    if feeder_code:
        matches = master.get("byFeederCode", {}).get(_clean_text(feeder_code).upper())
        if matches:
            return matches[0]
    return None


def detect_interval_minutes(timestamps: Sequence[dt.datetime]) -> int:
    if len(timestamps) < 2:
        return 15
    diffs = []
    for a, b in zip(timestamps, timestamps[1:]):
        delta_min = (b - a).total_seconds() / 60.0
        if 0 < delta_min <= 180:
            diffs.append(delta_min)
    if not diffs:
        return 15
    med = statistics.median(diffs)
    for standard in (15, 30, 60):
        if abs(med - standard) <= 3.0:
            return standard
    return max(1, int(round(med)))


def detect_cumulative(values: Sequence[Optional[float]]) -> bool:
    clean = [v for v in values if v is not None]
    if len(clean) < 5:
        return False
    diffs = [b - a for a, b in zip(clean, clean[1:])]
    non_dec = sum(1 for d in diffs if d >= -1e-9)
    pos_diffs = [d for d in diffs if d > 0]
    if not pos_diffs:
        return False
    med_step = statistics.median(pos_diffs)
    span = max(clean) - min(clean)
    return (non_dec / len(diffs) >= 0.98) and (med_step > 0) and (span >= med_step * max(3.0, 0.5 * len(pos_diffs)))


def _round_opt(val: Optional[float], digits: int = 3) -> Optional[float]:
    return None if val is None else round(val, digits)


def _export_xlsx_report(report: Dict[str, Any], records: List[Dict[str, Any]], out_path: str, include_secondary: bool) -> None:
    import openpyxl
    from openpyxl.styles import Alignment, Font, PatternFill
    from openpyxl.utils import get_column_letter

    wb = openpyxl.Workbook()
    header_fill = PatternFill(start_color="1E3A5F", end_color="1E3A5F", fill_type="solid")
    header_font = Font(color="FFFFFF", bold=True)
    alert_fill = PatternFill(start_color="FEF3C7", end_color="FEF3C7", fill_type="solid")
    crit_fill = PatternFill(start_color="FEE2E2", end_color="FEE2E2", fill_type="solid")

    def style_header(ws, row_idx=1):
        for cell in ws[row_idx]:
            cell.fill = header_fill
            cell.font = header_font
            cell.alignment = Alignment(horizontal="center", vertical="center")

    def autofit(ws, max_w=42):
        for col_idx, col_cells in enumerate(ws.columns, start=1):
            best = 10
            for c in col_cells[:200]:
                if c.value is not None:
                    best = max(best, min(max_w, len(str(c.value)) + 2))
            ws.column_dimensions[get_column_letter(col_idx)].width = best

    # Sheet 1: Summary
    ws = wb.active
    ws.title = "Summary"
    ws.append(["Metric", "Value"])
    style_header(ws)
    fm = report.get("feederMaster") or {}
    kpis = report.get("kpis", {})
    unit_lbl = "Primary" if report.get("usePrimary") else "Secondary (raw)"
    rows_kv = [
        ("Feeder Code", fm.get("feederCode") or report.get("feederCode") or "-"),
        ("Feeder Name", fm.get("feederName") or "-"),
        ("Substation", fm.get("substationName") or "-"),
        ("MSN", report.get("msn") or "-"),
        ("Voltage Level", fm.get("voltageLevel") or "-"),
        ("Mode / Category", f"{fm.get('mode', '')} / {fm.get('category', '')}".strip(" /") or "-"),
        ("Region / Circle / Division", " / ".join(x for x in [fm.get("region"), fm.get("circle"), fm.get("division")] if x) or "-"),
        ("Scaling Mode", unit_lbl),
        ("MF (Energy / Power)", report.get("scaling", {}).get("mf", 1.0)),
        ("Current MF (i-mf)", report.get("scaling", {}).get("iMf", 1.0)),
        ("Voltage MF (v-mf)", report.get("scaling", {}).get("vMf", 1.0)),
        ("Date Range", f"{report.get('dateRange', {}).get('start', '')} to {report.get('dateRange', {}).get('end', '')}"),
        ("Detected Interval (min)", report.get("intervalMinutes")),
        ("Reading Mode", report.get("readingMode")),
        ("Source Files", ", ".join(report.get("sourceFiles", []))),
        ("Valid Records", kpis.get("recordCount")),
        ("Expected Records", kpis.get("expectedCount")),
        ("Data Coverage (%)", kpis.get("coveragePercent")),
        ("Total kWh", kpis.get("totalKwh")),
        ("Total kVAh", kpis.get("totalKvah")),
        ("Average Power Factor", kpis.get("avgPowerFactor")),
        ("Average Load (kW)", kpis.get("avgKw")),
        ("Peak Demand / MD (kW)", kpis.get("peakKw")),
        ("MD Timestamp (kW)", kpis.get("peakKwTime")),
        ("Peak Apparent Demand (kVA)", kpis.get("peakKva")),
        ("Load Factor (%)", kpis.get("loadFactorPercent")),
        ("Reverse Order Corrected", "Yes" if report.get("sortedFromReverse") else "No"),
        ("Duplicates Removed", report.get("duplicatesRemoved", 0)),
        ("Alert Count", len(report.get("alerts", []))),
    ]
    for k, v in rows_kv:
        ws.append([k, v])
    autofit(ws)

    # Sheet 2: TOU Breakdown
    ws_tou = wb.create_sheet("TOU Breakdown")
    ws_tou.append(["TOU Slot", "Intervals", "Total kWh", "kWh Share (%)", "Total kVAh", "Avg kW", "Max kW", "Avg PF"])
    style_header(ws_tou)
    for row in report.get("touSummary", []):
        ws_tou.append([
            row["slot"], row["intervals"], row["kwh"], row["kwhSharePercent"],
            row["kvah"], row["avgKw"], row["maxKw"], row["avgPf"],
        ])
    autofit(ws_tou)

    # Sheet 3: Daily Summary
    ws_day = wb.create_sheet("Daily Summary")
    ws_day.append(["Date", "Records", "Expected", "Coverage (%)", "Total kWh", "Total kVAh", "Avg kW", "Peak kW", "Peak Time", "Load Factor (%)", "Avg PF"])
    style_header(ws_day)
    for d in report.get("dailySummary", []):
        ws_day.append([
            d["date"], d["records"], d["expected"], d["coveragePercent"],
            d["kwh"], d["kvah"], d["avgKw"], d["peakKw"], d["peakKwTime"],
            d["loadFactorPercent"], d["avgPf"],
        ])
    autofit(ws_day)

    # Sheet 4: 24h Profile
    ws_hr = wb.create_sheet("24h Profile")
    ws_hr.append(["Hour", "Label", "TOU Slot", "Samples", "Avg kW", "Max kW", "Avg kVA", "Avg PF"])
    style_header(ws_hr)
    for h in report.get("hourlyProfile", []):
        ws_hr.append([h["hour"], h["label"], h["touSlot"], h["samples"], h["avgKw"], h["maxKw"], h["avgKva"], h["avgPf"]])
    autofit(ws_hr)

    # Sheet 5: Alerts
    ws_al = wb.create_sheet("Alerts")
    ws_al.append(["Severity", "Category", "Message", "Count"])
    style_header(ws_al)
    for a in report.get("alerts", []):
        ws_al.append([a["severity"], a["category"], a["message"], a.get("count", "")])
        fill = crit_fill if a["severity"] == "critical" else alert_fill
        ws_al.cell(row=ws_al.max_row, column=1).fill = fill
    if not report.get("alerts"):
        ws_al.append(["ok", "none", "No missing-interval or zero-phase alerts detected.", 0])
    autofit(ws_al, max_w=72)

    # Sheet 6: Interval Data
    ws_data = wb.create_sheet("Interval Data")
    headers = ["Meter Time", "MSN", "TOU Slot", "kWh", "kVAh", "kW", "kVA", "PF", "Vr", "Vy", "Vb", "Ir", "Iy", "Ib", "In"]
    if include_secondary:
        headers += ["Raw kWh", "Raw kVAh", "Raw Vr", "Raw Vy", "Raw Vb", "Raw Ir", "Raw Iy", "Raw Ib"]
    ws_data.append(headers)
    style_header(ws_data)
    for r in records:
        row_vals = [
            r["timestamp"].strftime("%Y-%m-%d %H:%M:%S"),
            r["msn"], r["touSlot"],
            r["kwh"], r["kvah"], r["kw"], r["kva"], r["pf"],
            r["vr"], r["vy"], r["vb"], r["ir"], r["iy"], r["ib"], r["in"],
        ]
        if include_secondary:
            row_vals += [
                r["raw_kwh"], r["raw_kvah"],
                r["raw_vr"], r["raw_vy"], r["raw_vb"],
                r["raw_ir"], r["raw_iy"], r["raw_ib"],
            ]
        ws_data.append(row_vals)
    autofit(ws_data, max_w=24)

    os.makedirs(os.path.dirname(os.path.abspath(out_path)), exist_ok=True)
    wb.save(out_path)


def _render_charts(report: Dict[str, Any], records: List[Dict[str, Any]], output_dir: str, prefix: str) -> List[str]:
    chart_paths: List[str] = []
    try:
        import matplotlib
        matplotlib.use("Agg", force=True)
        import matplotlib.dates as mdates
        import matplotlib.pyplot as plt
    except Exception:
        return chart_paths

    os.makedirs(output_dir, exist_ok=True)
    fm = report.get("feederMaster") or {}
    title_id = f"Feeder {fm.get('feederCode', '')} ({fm.get('feederName', '')}) • {report.get('msn', '')}".strip()
    scale_tag = "Primary" if report.get("usePrimary") else "Secondary Raw"
    slot_colors = {"Peak": "#ef4444", "Normal": "#3b82f6", "Off-Peak": "#10b981"}

    # Chart 1: Load Profile (kW & kVA) with MD marker
    times = [r["timestamp"] for r in records]
    kws = [r["kw"] for r in records]
    kvas = [r["kva"] for r in records]
    if times and any(v is not None for v in kws):
        fig, ax = plt.subplots(figsize=(10, 4.2))
        ax.plot(times, [v if v is not None else float("nan") for v in kws], label="Active Power (kW)", color="#2563eb", linewidth=1.4)
        if any(v is not None for v in kvas):
            ax.plot(times, [v if v is not None else float("nan") for v in kvas], label="Apparent Power (kVA)", color="#f59e0b", linewidth=1.1, alpha=0.8)
        peak_kw = report.get("kpis", {}).get("peakKw")
        peak_time_str = report.get("kpis", {}).get("peakKwTime")
        if peak_kw is not None and peak_time_str:
            pt = parse_datetime(peak_time_str)
            if pt:
                ax.scatter([pt], [peak_kw], color="#dc2626", zorder=5, s=45, label=f"MD: {peak_kw:.2f} kW")
        ax.set_title(f"Load Profile ({scale_tag}) — {title_id}", fontsize=11, fontweight="bold")
        ax.set_ylabel("Power (kW / kVA)")
        ax.grid(True, linestyle="--", alpha=0.35)
        ax.legend(loc="upper right", fontsize=8)
        ax.xaxis.set_major_formatter(mdates.DateFormatter("%d-%b\n%H:%M"))
        plt.tight_layout()
        p1 = os.path.join(output_dir, f"{prefix}_load_profile.png")
        fig.savefig(p1, dpi=140, bbox_inches="tight")
        plt.close(fig)
        chart_paths.append(p1)

    # Chart 2: 24-hour Average Load Profile colored by TOU slot
    hourly = report.get("hourlyProfile", [])
    if hourly:
        fig, ax = plt.subplots(figsize=(9.5, 4.0))
        hrs = [h["hour"] for h in hourly]
        avg_vals = [h["avgKw"] or 0.0 for h in hourly]
        max_vals = [h["maxKw"] or 0.0 for h in hourly]
        colors = [slot_colors.get(h["touSlot"], "#64748b") for h in hourly]
        ax.bar(hrs, avg_vals, color=colors, alpha=0.85, label="Avg kW (by TOU slot)")
        ax.plot(hrs, max_vals, color="#0f172a", marker="o", markersize=3, linewidth=1.3, label="Max kW")
        ax.set_xticks(range(0, 24))
        ax.set_xticklabels([f"{h:02d}" for h in range(24)], fontsize=8)
        ax.set_xlabel("Hour of Day")
        ax.set_ylabel("Power (kW)")
        ax.set_title(f"24-Hour Load Profile & Indian TOD Slots ({scale_tag}) — {title_id}", fontsize=11, fontweight="bold")
        ax.grid(True, axis="y", linestyle="--", alpha=0.35)
        from matplotlib.patches import Patch
        legend_items = [Patch(facecolor=c, label=n) for n, c in slot_colors.items()]
        handles, labels = ax.get_legend_handles_labels()
        ax.legend(handles=handles + legend_items, fontsize=8, ncol=3, loc="upper left")
        plt.tight_layout()
        p2 = os.path.join(output_dir, f"{prefix}_tou_24h.png")
        fig.savefig(p2, dpi=140, bbox_inches="tight")
        plt.close(fig)
        chart_paths.append(p2)

    # Chart 3: Daily Energy & Phase Currents
    daily = report.get("dailySummary", [])
    has_curr = any((r["ir"] is not None or r["iy"] is not None or r["ib"] is not None) for r in records)
    if daily or has_curr:
        nrows = 2 if (daily and has_curr) else 1
        fig, axes = plt.subplots(nrows, 1, figsize=(9.5, 3.6 * nrows))
        if nrows == 1:
            axes = [axes]
        idx = 0
        if daily:
            ax = axes[idx]
            idx += 1
            dates = [d["date"] for d in daily]
            kwhs = [d["kwh"] or 0.0 for d in daily]
            lfs = [d["loadFactorPercent"] or 0.0 for d in daily]
            ax.bar(dates, kwhs, color="#3b82f6", alpha=0.85, label="Daily kWh")
            ax.set_ylabel("Energy (kWh)", color="#1d4ed8")
            ax.tick_params(axis="x", rotation=25)
            ax.set_title(f"Daily Consumption & Load Factor — {title_id}", fontsize=10, fontweight="bold")
            ax.grid(True, axis="y", linestyle="--", alpha=0.35)
            ax2 = ax.twinx()
            ax2.plot(dates, lfs, color="#ef4444", marker="s", linewidth=1.4, label="Load Factor (%)")
            ax2.set_ylabel("Load Factor (%)", color="#b91c1c")
            ax2.set_ylim(0, max(105, max(lfs) + 10 if lfs else 105))
        if has_curr:
            ax = axes[idx]
            for key, label, col in (("ir", "Ir", "#ef4444"), ("iy", "Iy", "#eab308"), ("ib", "Ib", "#2563eb")):
                vals = [r[key] if r[key] is not None else float("nan") for r in records]
                ax.plot(times, vals, label=label, color=col, linewidth=1.1)
            ax.set_title(f"Phase Currents ({scale_tag}) — {title_id}", fontsize=10, fontweight="bold")
            ax.set_ylabel("Current (A)")
            ax.grid(True, linestyle="--", alpha=0.35)
            ax.legend(loc="upper right", fontsize=8, ncol=3)
            ax.xaxis.set_major_formatter(mdates.DateFormatter("%d-%b\n%H:%M"))
        plt.tight_layout()
        p3 = os.path.join(output_dir, f"{prefix}_daily_phases.png")
        fig.savefig(p3, dpi=140, bbox_inches="tight")
        plt.close(fig)
        chart_paths.append(p3)

    return chart_paths


def analyze_load_survey(
    file_paths: Sequence[str],
    feeder_master_path: Optional[str] = None,
    msn: Optional[str] = None,
    feeder_code: Optional[str] = None,
    date_from: Optional[str] = None,
    date_to: Optional[str] = None,
    tou_slots: Optional[Sequence[Dict[str, str]]] = None,
    use_primary: bool = True,
    include_secondary: bool = False,
    col_overrides: Optional[Dict[str, str]] = None,
    output_dir: Optional[str] = None,
    report_prefix: Optional[str] = None,
) -> Dict[str, Any]:
    """Run full utility load-survey analysis, optional Feeder Master join, and exports."""
    if not file_paths:
        raise ValueError("No load-survey files provided.")

    slots = normalize_tou_slots(tou_slots)
    master = load_feeder_master(feeder_master_path) if (feeder_master_path and os.path.exists(feeder_master_path)) else None

    target_msn = msn.strip().upper() if msn and msn.strip() else None
    target_fcode = _clean_text(feeder_code) if feeder_code and feeder_code.strip() else None
    resolved_fm = resolve_feeder(master, msn=target_msn, feeder_code=target_fcode)
    if resolved_fm and not target_msn:
        target_msn = resolved_fm.get("msn") or None

    d_from = parse_date_filter(date_from)
    d_to = parse_date_filter(date_to)

    raw_records: List[Dict[str, Any]] = []
    source_files: List[str] = []
    saw_reverse = False
    detected_cols_summary: Dict[str, Optional[str]] = {}

    for fp in file_paths:
        if not os.path.exists(fp):
            raise FileNotFoundError(f"File not found: {fp}")
        source_files.append(os.path.basename(fp))
        headers, rows, _meta = read_table_rows(fp)
        if not rows:
            continue
        cols = detect_columns(headers, col_overrides)
        if not detected_cols_summary:
            detected_cols_summary = cols
        if not cols["timestamp"]:
            raise ValueError(f"Could not detect a timestamp column in {os.path.basename(fp)}. Available columns: {headers}")

        prev_ts: Optional[dt.datetime] = None
        for r in rows:
            row_msn = _clean_text(r.get(cols["msn"]) if cols["msn"] else "").upper()
            row_fcode = _clean_text(r.get(cols["feeder_code"]) if cols["feeder_code"] else "")
            if target_msn and row_msn and row_msn != target_msn:
                continue
            if target_fcode and row_fcode and row_fcode.upper() != target_fcode.upper():
                continue
            ts = parse_datetime(r.get(cols["timestamp"]))
            if not ts:
                continue
            if prev_ts is not None and ts < prev_ts:
                saw_reverse = True
            prev_ts = ts
            if d_from and ts.date() < d_from:
                continue
            if d_to and ts.date() > d_to:
                continue
            raw_records.append({
                "timestamp": ts,
                "msn": row_msn or (target_msn or ""),
                "feeder_code": row_fcode,
                "mdm_time": parse_datetime(r.get(cols["mdm_time"])) if cols["mdm_time"] else None,
                "sample_id": _clean_text(r.get(cols["sample_id"])) if cols["sample_id"] else "",
                "raw_kwh": _to_float(r.get(cols["kwh"])) if cols["kwh"] else None,
                "raw_kvah": _to_float(r.get(cols["kvah"])) if cols["kvah"] else None,
                "raw_kw": _to_float(r.get(cols["kw"])) if cols["kw"] else None,
                "raw_kva": _to_float(r.get(cols["kva"])) if cols["kva"] else None,
                "raw_vr": _to_float(r.get(cols["vr"])) if cols["vr"] else None,
                "raw_vy": _to_float(r.get(cols["vy"])) if cols["vy"] else None,
                "raw_vb": _to_float(r.get(cols["vb"])) if cols["vb"] else None,
                "raw_ir": _to_float(r.get(cols["ir"])) if cols["ir"] else None,
                "raw_iy": _to_float(r.get(cols["iy"])) if cols["iy"] else None,
                "raw_ib": _to_float(r.get(cols["ib"])) if cols["ib"] else None,
                "raw_in": _to_float(r.get(cols["in"])) if cols["in"] else None,
            })

    if not raw_records:
        label = target_msn or target_fcode or "selected files"
        raise ValueError(f"No matching interval records found for {label} (date filter: {date_from or '*'} to {date_to or '*'}).")

    # Resolve Feeder Master from data MSN if not passed explicitly
    if not resolved_fm and master:
        first_msn = next((r["msn"] for r in raw_records if r["msn"]), "")
        if first_msn:
            resolved_fm = resolve_feeder(master, msn=first_msn)
            if not target_msn:
                target_msn = first_msn
    elif not target_msn:
        target_msn = next((r["msn"] for r in raw_records if r["msn"]), "")

    # Deduplicate by (msn, timestamp), keeping latest MDM entry time / sample id
    dedup_map: Dict[Tuple[str, dt.datetime], Dict[str, Any]] = {}
    for rec in raw_records:
        key = (rec["msn"], rec["timestamp"])
        existing = dedup_map.get(key)
        if existing is None:
            dedup_map[key] = rec
        else:
            new_t = rec["mdm_time"] or dt.datetime.min
            old_t = existing["mdm_time"] or dt.datetime.min
            if (new_t, rec["sample_id"]) >= (old_t, existing["sample_id"]):
                dedup_map[key] = rec
    duplicates_removed = len(raw_records) - len(dedup_map)

    records = sorted(dedup_map.values(), key=lambda x: x["timestamp"])
    timestamps = [r["timestamp"] for r in records]
    interval_min = detect_interval_minutes(timestamps)
    interval_hours = interval_min / 60.0

    # Determine cumulative vs interval readings
    is_cum_kwh = detect_cumulative([r["raw_kwh"] for r in records])
    is_cum_kvah = detect_cumulative([r["raw_kvah"] for r in records])
    reading_mode = "cumulative" if (is_cum_kwh or is_cum_kvah) else "interval"

    mf = (resolved_fm.get("mf", 1.0) if (resolved_fm and use_primary) else 1.0) or 1.0
    i_mf = (resolved_fm.get("iMf", 1.0) if (resolved_fm and use_primary) else 1.0) or 1.0
    v_mf = (resolved_fm.get("vMf", 1.0) if (resolved_fm and use_primary) else 1.0) or 1.0

    prev_raw_kwh: Optional[float] = None
    prev_raw_kvah: Optional[float] = None

    enriched: List[Dict[str, Any]] = []
    for r in records:
        rkwh = r["raw_kwh"]
        rkvah = r["raw_kvah"]
        if is_cum_kwh and rkwh is not None:
            step_kwh = (rkwh - prev_raw_kwh) if (prev_raw_kwh is not None and rkwh >= prev_raw_kwh) else None
            prev_raw_kwh = rkwh
        else:
            step_kwh = rkwh
        if is_cum_kvah and rkvah is not None:
            step_kvah = (rkvah - prev_raw_kvah) if (prev_raw_kvah is not None and rkvah >= prev_raw_kvah) else None
            prev_raw_kvah = rkvah
        else:
            step_kvah = rkvah

        kwh = (step_kwh * mf) if step_kwh is not None else None
        kvah = (step_kvah * mf) if step_kvah is not None else None
        kw = (r["raw_kw"] * mf) if r["raw_kw"] is not None else ((kwh / interval_hours) if kwh is not None else None)
        kva = (r["raw_kva"] * mf) if r["raw_kva"] is not None else ((kvah / interval_hours) if kvah is not None else None)
        pf = (kwh / kvah) if (kwh is not None and kvah is not None and kvah > 0) else None
        if pf is not None:
            pf = min(1.0, max(0.0, pf))

        vr = (r["raw_vr"] * v_mf) if r["raw_vr"] is not None else None
        vy = (r["raw_vy"] * v_mf) if r["raw_vy"] is not None else None
        vb = (r["raw_vb"] * v_mf) if r["raw_vb"] is not None else None
        ir = (r["raw_ir"] * i_mf) if r["raw_ir"] is not None else None
        iy = (r["raw_iy"] * i_mf) if r["raw_iy"] is not None else None
        ib = (r["raw_ib"] * i_mf) if r["raw_ib"] is not None else None
        in_c = (r["raw_in"] * i_mf) if r["raw_in"] is not None else None

        enriched.append({
            **r,
            "touSlot": assign_tou_slot(r["timestamp"], slots),
            "kwh": _round_opt(kwh, 4),
            "kvah": _round_opt(kvah, 4),
            "kw": _round_opt(kw, 3),
            "kva": _round_opt(kva, 3),
            "pf": _round_opt(pf, 4),
            "vr": _round_opt(vr, 2),
            "vy": _round_opt(vy, 2),
            "vb": _round_opt(vb, 2),
            "ir": _round_opt(ir, 3),
            "iy": _round_opt(iy, 3),
            "ib": _round_opt(ib, 3),
            "in": _round_opt(in_c, 3),
        })

    # KPIs
    total_kwh = sum(r["kwh"] for r in enriched if r["kwh"] is not None)
    total_kvah = sum(r["kvah"] for r in enriched if r["kvah"] is not None)
    valid_kw = [(r["kw"], r["timestamp"]) for r in enriched if r["kw"] is not None]
    valid_kva = [r["kva"] for r in enriched if r["kva"] is not None]
    avg_kw = (sum(v for v, _ in valid_kw) / len(valid_kw)) if valid_kw else None
    peak_kw, peak_kw_ts = max(valid_kw, key=lambda x: x[0]) if valid_kw else (None, None)
    peak_kva = max(valid_kva) if valid_kva else None
    load_factor = (avg_kw / peak_kw * 100.0) if (avg_kw is not None and peak_kw is not None and peak_kw > 0) else None
    avg_pf = (total_kwh / total_kvah) if total_kvah > 0 else None
    if avg_pf is not None:
        avg_pf = min(1.0, max(0.0, avg_pf))

    first_ts, last_ts = timestamps[0], timestamps[-1]
    expected_count = int(round((last_ts - first_ts).total_seconds() / 60.0 / interval_min)) + 1
    coverage_pct = min(100.0, (len(enriched) / expected_count * 100.0)) if expected_count > 0 else 100.0

    # TOU Breakdown
    tou_buckets: Dict[str, List[Dict[str, Any]]] = defaultdict(list)
    ordered_slot_names: List[str] = []
    for s in slots:
        if s["name"] not in ordered_slot_names:
            ordered_slot_names.append(s["name"])
    for r in enriched:
        tou_buckets[r["touSlot"]].append(r)
        if r["touSlot"] not in ordered_slot_names:
            ordered_slot_names.append(r["touSlot"])

    tou_summary = []
    for sname in ordered_slot_names:
        items = tou_buckets.get(sname, [])
        skwh = sum(x["kwh"] for x in items if x["kwh"] is not None)
        skvah = sum(x["kvah"] for x in items if x["kvah"] is not None)
        skws = [x["kw"] for x in items if x["kw"] is not None]
        tou_summary.append({
            "slot": sname,
            "intervals": len(items),
            "kwh": round(skwh, 3),
            "kwhSharePercent": round(skwh / total_kwh * 100.0, 2) if total_kwh > 0 else 0.0,
            "kvah": round(skvah, 3),
            "avgKw": _round_opt(sum(skws) / len(skws), 3) if skws else None,
            "maxKw": _round_opt(max(skws), 3) if skws else None,
            "avgPf": _round_opt(min(1.0, skwh / skvah), 4) if skvah > 0 else None,
        })

    # Daily Summary
    day_buckets: Dict[str, List[Dict[str, Any]]] = defaultdict(list)
    for r in enriched:
        day_buckets[r["timestamp"].strftime("%Y-%m-%d")].append(r)
    expected_per_day = int(round(1440 / interval_min))
    daily_summary = []
    for dkey in sorted(day_buckets.keys()):
        items = day_buckets[dkey]
        dkwh = sum(x["kwh"] for x in items if x["kwh"] is not None)
        dkvah = sum(x["kvah"] for x in items if x["kvah"] is not None)
        dkws = [(x["kw"], x["timestamp"]) for x in items if x["kw"] is not None]
        d_avg = (sum(v for v, _ in dkws) / len(dkws)) if dkws else None
        d_pk, d_pk_ts = max(dkws, key=lambda x: x[0]) if dkws else (None, None)
        daily_summary.append({
            "date": dkey,
            "records": len(items),
            "expected": expected_per_day,
            "coveragePercent": round(min(100.0, len(items) / expected_per_day * 100.0), 2) if expected_per_day else 100.0,
            "kwh": round(dkwh, 3),
            "kvah": round(dkvah, 3),
            "avgKw": _round_opt(d_avg, 3),
            "peakKw": _round_opt(d_pk, 3),
            "peakKwTime": d_pk_ts.strftime("%Y-%m-%d %H:%M") if d_pk_ts else "",
            "loadFactorPercent": _round_opt((d_avg / d_pk * 100.0), 2) if (d_avg is not None and d_pk and d_pk > 0) else None,
            "avgPf": _round_opt(min(1.0, dkwh / dkvah), 4) if dkvah > 0 else None,
        })

    # 24h Average Profile
    hr_buckets: Dict[int, List[Dict[str, Any]]] = defaultdict(list)
    for r in enriched:
        hr_buckets[r["timestamp"].hour].append(r)
    hourly_profile = []
    for h in range(24):
        items = hr_buckets.get(h, [])
        hkws = [x["kw"] for x in items if x["kw"] is not None]
        hkvas = [x["kva"] for x in items if x["kva"] is not None]
        hkwh = sum(x["kwh"] for x in items if x["kwh"] is not None)
        hkvah = sum(x["kvah"] for x in items if x["kvah"] is not None)
        hourly_profile.append({
            "hour": h,
            "label": f"{h:02d}:00",
            "touSlot": assign_tou_slot(dt.datetime(2026, 1, 1, h, 0), slots),
            "samples": len(items),
            "avgKw": _round_opt(sum(hkws) / len(hkws), 3) if hkws else None,
            "maxKw": _round_opt(max(hkws), 3) if hkws else None,
            "avgKva": _round_opt(sum(hkvas) / len(hkvas), 3) if hkvas else None,
            "avgPf": _round_opt(min(1.0, hkwh / hkvah), 4) if hkvah > 0 else None,
        })

    # Data quality & anomaly alerts
    alerts: List[Dict[str, Any]] = []
    gap_count = 0
    missing_intervals = 0
    sample_gaps: List[str] = []
    for a, b in zip(timestamps, timestamps[1:]):
        delta_min = (b - a).total_seconds() / 60.0
        if delta_min > interval_min * 1.1:
            gap_count += 1
            miss = max(1, int(round(delta_min / interval_min)) - 1)
            missing_intervals += miss
            if len(sample_gaps) < 3:
                sample_gaps.append(f"{a.strftime('%d-%b %H:%M')} -> {b.strftime('%d-%b %H:%M')} ({miss} missing)")
    if gap_count > 0:
        alerts.append({
            "severity": "warning",
            "category": "missing_intervals",
            "count": missing_intervals,
            "message": f"Detected {missing_intervals} missing interval(s) across {gap_count} gap(s). Examples: {'; '.join(sample_gaps)}",
        })

    # Zero-phase current check (using raw secondary values so scaling doesn't affect threshold)
    for ph_key, v_key, ph_label in (("raw_ir", "raw_vr", "R"), ("raw_iy", "raw_vy", "Y"), ("raw_ib", "raw_vb", "B")):
        other_keys = [k for k in ("raw_ir", "raw_iy", "raw_ib") if k != ph_key]
        zero_hits = 0
        for r in enriched:
            cur = r[ph_key]
            volt = r[v_key]
            other_active = any((r[ok] is not None and r[ok] > 0.01) for ok in other_keys)
            if cur is not None and abs(cur) <= 1e-6 and (volt is None or volt > 10.0) and other_active:
                zero_hits += 1
        if zero_hits > 0:
            pct = round(zero_hits / len(enriched) * 100.0, 1)
            alerts.append({
                "severity": "critical" if pct >= 50.0 else "warning",
                "category": "zero_phase_current",
                "count": zero_hits,
                "message": f"I{ph_label.lower()} = 0 A in {zero_hits}/{len(enriched)} intervals ({pct}%) while voltage and other phase currents are active (check {ph_label}-phase CT or 3-wire metering).",
            })

    # Voltage unbalance check across active 3-phase rows
    unbal_vals = []
    for r in enriched:
        vs = [r["raw_vr"], r["raw_vy"], r["raw_vb"]]
        if all(v is not None and v > 10.0 for v in vs):
            mean_v = sum(vs) / 3.0
            max_dev = max(abs(v - mean_v) for v in vs)
            unbal_vals.append(max_dev / mean_v * 100.0)
    if unbal_vals and max(unbal_vals) > 5.0:
        alerts.append({
            "severity": "warning",
            "category": "voltage_unbalance",
            "count": sum(1 for u in unbal_vals if u > 5.0),
            "message": f"Peak voltage unbalance reached {max(unbal_vals):.2f}% (avg {sum(unbal_vals)/len(unbal_vals):.2f}%).",
        })

    if saw_reverse:
        alerts.append({
            "severity": "info",
            "category": "chronology",
            "count": len(enriched),
            "message": "Source Meter time rows were reverse-chronological and automatically sorted ascending.",
        })
    if duplicates_removed > 0:
        alerts.append({
            "severity": "info",
            "category": "duplicates",
            "count": duplicates_removed,
            "message": f"Removed {duplicates_removed} duplicate timestamp row(s), keeping latest MDM entry.",
        })
    if resolved_fm and resolved_fm.get("feederNameWarning"):
        alerts.append({
            "severity": "info",
            "category": "feeder_name",
            "count": 1,
            "message": resolved_fm["feederNameWarning"],
        })
    if master and not resolved_fm and use_primary:
        alerts.append({
            "severity": "warning",
            "category": "master_match",
            "count": 1,
            "message": f"MSN {target_msn or '-'} not found in Feeder Master ({master['sourceFile']}); MF defaulted to 1.0.",
        })
    elif not master and use_primary:
        alerts.append({
            "severity": "info",
            "category": "master_match",
            "count": 1,
            "message": "No Feeder Master file supplied; values shown with MF = 1.0 (raw meter scale).",
        })

    report: Dict[str, Any] = {
        "ok": True,
        "msn": target_msn,
        "feederCode": (resolved_fm.get("feederCode") if resolved_fm else (target_fcode or "")),
        "feederMaster": resolved_fm,
        "sourceFiles": source_files,
        "usePrimary": bool(use_primary),
        "includeSecondary": bool(include_secondary),
        "scaling": {"mf": mf, "iMf": i_mf, "vMf": v_mf},
        "intervalMinutes": interval_min,
        "readingMode": reading_mode,
        "sortedFromReverse": saw_reverse,
        "duplicatesRemoved": duplicates_removed,
        "detectedColumns": detected_cols_summary,
        "touSlots": slots,
        "dateRange": {
            "start": first_ts.strftime("%Y-%m-%d %H:%M"),
            "end": last_ts.strftime("%Y-%m-%d %H:%M"),
        },
        "kpis": {
            "recordCount": len(enriched),
            "expectedCount": expected_count,
            "coveragePercent": round(coverage_pct, 2),
            "totalKwh": round(total_kwh, 3),
            "totalKvah": round(total_kvah, 3),
            "avgPowerFactor": _round_opt(avg_pf, 4),
            "avgKw": _round_opt(avg_kw, 3),
            "peakKw": _round_opt(peak_kw, 3),
            "peakKwTime": peak_kw_ts.strftime("%Y-%m-%d %H:%M") if peak_kw_ts else "",
            "peakKva": _round_opt(peak_kva, 3),
            "loadFactorPercent": _round_opt(load_factor, 2),
        },
        "touSummary": tou_summary,
        "dailySummary": daily_summary,
        "hourlyProfile": hourly_profile,
        "alerts": alerts,
        "xlsxPath": "",
        "jsonPath": "",
        "charts": [],
    }

    if output_dir:
        os.makedirs(output_dir, exist_ok=True)
        safe_id = re.sub(r"[^A-Za-z0-9_-]+", "_", report["feederCode"] or report["msn"] or "feeder").strip("_") or "feeder"
        prefix = report_prefix or f"feeder_{safe_id}"
        xlsx_path = os.path.join(output_dir, f"{prefix}_report.xlsx")
        json_path = os.path.join(output_dir, f"{prefix}_summary.json")
        _export_xlsx_report(report, enriched, xlsx_path, include_secondary=include_secondary)
        charts = _render_charts(report, enriched, output_dir, prefix)
        report["xlsxPath"] = xlsx_path
        report["jsonPath"] = json_path
        report["charts"] = charts
        with open(json_path, "w", encoding="utf-8") as fh:
            json.dump(report, fh, indent=2, ensure_ascii=False)

    return report


def generate_sandbox_script(
    file_names: Sequence[str],
    feeder_master_name: Optional[str] = None,
    msn: Optional[str] = None,
    feeder_code: Optional[str] = None,
    date_from: Optional[str] = None,
    date_to: Optional[str] = None,
    use_primary: bool = True,
    include_secondary: bool = False,
    tou_slots: Optional[Sequence[Dict[str, str]]] = None,
) -> str:
    """Emit clean, editable Python code for the Sandbox Editor."""
    files_repr = json.dumps(list(file_names))
    fm_repr = json.dumps(feeder_master_name) if feeder_master_name else "None"
    slots_repr = json.dumps(normalize_tou_slots(tou_slots), indent=2)
    return (
        "import json\n"
        "from utility_analytics import analyze_load_survey\n\n"
        f"FILES = {files_repr}\n"
        f"FEEDER_MASTER = {fm_repr}\n"
        f"TOU_SLOTS = {slots_repr}\n\n"
        "report = analyze_load_survey(\n"
        "    file_paths=FILES,\n"
        "    feeder_master_path=FEEDER_MASTER,\n"
        f"    msn={json.dumps(msn or None)},\n"
        f"    feeder_code={json.dumps(feeder_code or None)},\n"
        f"    date_from={json.dumps(date_from or None)},\n"
        f"    date_to={json.dumps(date_to or None)},\n"
        "    tou_slots=TOU_SLOTS,\n"
        f"    use_primary={'True' if use_primary else 'False'},\n"
        f"    include_secondary={'True' if include_secondary else 'False'},\n"
        "    output_dir=OUTPUT_DIR,\n"
        ")\n\n"
        "print('=== Feeder Load Profile & TOU Report ===')\n"
        "print(f\"Feeder: {report['feederCode']} | MSN: {report['msn']} | Interval: {report['intervalMinutes']} min ({report['readingMode']})\")\n"
        "print(f\"Scaling: {'Primary' if report['usePrimary'] else 'Secondary Raw'} | MF={report['scaling']['mf']}, i-mf={report['scaling']['iMf']}, v-mf={report['scaling']['vMf']}\")\n"
        "print('KPIs:', json.dumps(report['kpis'], indent=2))\n"
        "print('\\nTOU Breakdown:')\n"
        "for s in report['touSummary']:\n"
        "    print(f\"  {s['slot']:<9} kWh={s['kwh']:>10.2f} ({s['kwhSharePercent']:>5.1f}%) | Avg kW={s['avgKw']} | Max kW={s['maxKw']} | PF={s['avgPf']}\")\n"
        "print('\\nAlerts:')\n"
        "for a in report['alerts']:\n"
        "    print(f\"  [{a['severity'].upper()}] {a['message']}\")\n"
        "print('\\nSaved Excel:', report['xlsxPath'])\n"
        "print('Saved JSON :', report['jsonPath'])\n"
    )


def _cli_main() -> None:
    parser = argparse.ArgumentParser(description="PyPulse utility & load-survey analytics CLI")
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_master = sub.add_parser("parse-master", help="Parse Feeder Master Information into JSON index")
    p_master.add_argument("--input", required=True)
    p_master.add_argument("--output", required=True)

    p_rep = sub.add_parser("tou-report", help="Generate Load Profile & TOU report")
    p_rep.add_argument("--files", nargs="+", required=True)
    p_rep.add_argument("--master", default=None)
    p_rep.add_argument("--msn", default=None)
    p_rep.add_argument("--feeder-code", default=None)
    p_rep.add_argument("--date-from", default=None)
    p_rep.add_argument("--date-to", default=None)
    p_rep.add_argument("--tou-config", default=None)
    p_rep.add_argument("--secondary-only", action="store_true")
    p_rep.add_argument("--include-secondary", action="store_true")
    p_rep.add_argument("--col-overrides", default=None)
    p_rep.add_argument("--output-dir", required=True)
    p_rep.add_argument("--prefix", default=None)

    args = parser.parse_args()
    if args.cmd == "parse-master":
        idx = load_feeder_master(args.input)
        os.makedirs(os.path.dirname(os.path.abspath(args.output)), exist_ok=True)
        with open(args.output, "w", encoding="utf-8") as fh:
            json.dump(idx, fh, ensure_ascii=False)
        summary = {
            "ok": True,
            "sourceFile": idx["sourceFile"],
            "reportDownloadDateTime": idx["reportDownloadDateTime"],
            "officeName": idx["officeName"],
            "totalFeeders": idx["totalFeeders"],
            "output": args.output,
        }
        print(json.dumps(summary, ensure_ascii=False))
    elif args.cmd == "tou-report":
        slots = load_tou_config(args.tou_config) if args.tou_config else DEFAULT_TOU_SLOTS
        ov = json.loads(args.col_overrides) if args.col_overrides else None
        report = analyze_load_survey(
            file_paths=args.files,
            feeder_master_path=args.master,
            msn=args.msn,
            feeder_code=args.feeder_code,
            date_from=args.date_from,
            date_to=args.date_to,
            tou_slots=slots,
            use_primary=not args.secondary_only,
            include_secondary=args.include_secondary,
            col_overrides=ov,
            output_dir=args.output_dir,
            report_prefix=args.prefix,
        )
        print(json.dumps(report, ensure_ascii=False))


if __name__ == "__main__":
    _cli_main()
