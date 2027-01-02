import csv
import difflib
import json
import os
import re
import sys
import traceback


def _clean_col_name(col) -> str:
    text = str(col).replace("\ufeff", "").replace("\r", " ").replace("\n", " ")
    text = re.sub(r"\s+", " ", text).strip()
    return text


def _dedupe_columns(cols):
    seen = {}
    out = []
    for c in cols:
        name = _clean_col_name(c) or "column"
        count = seen.get(name, 0)
        if count == 0:
            out.append(name)
        else:
            out.append(f"{name}_{count + 1}")
        seen[name] = count + 1
    return out


def _detect_header_row(rows) -> int:
    """Detect the real table header row when reports have metadata banners above the table."""
    if not rows:
        return 0

    def non_empty_count(row):
        return sum(1 for cell in row if cell is not None and str(cell).strip() != "")

    def string_like_count(row):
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
    row0_is_data_header = row0_count >= max(3, int(0.75 * max_cols)) and string_like_count(rows[0]) >= max(1, int(0.5 * row0_count))
    if row0_is_data_header:
        return 0

    for i, r in enumerate(rows):
        c = counts[i]
        if c < max(3, int(0.6 * max_cols)):
            continue
        str_c = string_like_count(r)
        has_data_below = (i + 1 < len(rows) and counts[i + 1] >= max(2, int(0.5 * max_cols)))
        if str_c >= max(2, int(0.5 * c)) and (has_data_below or i == len(rows) - 1):
            return i
    return 0


def _read_csv_metadata(path: str, forced_sep=None):
    encodings = ("utf-8-sig", "utf-8", "cp1252", "latin-1")
    last_err = None
    for enc in encodings:
        try:
            with open(path, "r", encoding=enc, errors="strict", newline="") as fh:
                sample = fh.read(8192)
            break
        except UnicodeDecodeError as err:
            last_err = err
    else:
        enc = "latin-1"
        with open(path, "r", encoding=enc, errors="replace", newline="") as fh:
            sample = fh.read(8192)

    sep = forced_sep
    if sep is None:
        try:
            dialect = csv.Sniffer().sniff(sample, delimiters=",;\t|")
            sep = dialect.delimiter
        except csv.Error:
            sep_scores = {d: sample.count(d) for d in (",", "\t", ";", "|")}
            best = max(sep_scores, key=sep_scores.get)
            sep = best if sep_scores[best] > 0 else ","

    raw_rows = []
    with open(path, "r", encoding=enc, errors="replace", newline="") as fh:
        reader = csv.reader(fh, delimiter=sep)
        for idx, row in enumerate(reader):
            raw_rows.append(row)
            if idx >= 29:
                break

    header_row = _detect_header_row(raw_rows)
    return {
        "encoding": enc,
        "sep": sep,
        "header_row": header_row,
        "raw_preview": raw_rows[: min(8, len(raw_rows))],
    }


def _read_excel_metadata(path: str):
    import pandas as pd

    xls = pd.ExcelFile(path)
    best_sheet = xls.sheet_names[0]
    best_score = -1
    best_header = 0
    best_preview = []

    for sheet in xls.sheet_names:
        raw_df = pd.read_excel(xls, sheet_name=sheet, header=None, nrows=30)
        raw_rows = [["" if pd.isna(v) else str(v) for v in r] for r in raw_df.values.tolist()]
        if not raw_rows:
            continue
        header_row = _detect_header_row(raw_rows)
        non_empty_rows = sum(1 for r in raw_rows if any(str(v).strip() != "" for v in r))
        width = max((sum(1 for v in r if str(v).strip() != "") for r in raw_rows), default=0)
        score = non_empty_rows * max(1, width)
        if score > best_score:
            best_score = score
            best_sheet = sheet
            best_header = header_row
            best_preview = raw_rows[: min(8, len(raw_rows))]

    return {
        "sheet_name": best_sheet,
        "sheets": list(xls.sheet_names),
        "header_row": best_header,
        "raw_preview": best_preview,
    }


def load_dataset(path: str, sheet_name=None, header_row=None):
    """Smart loader for CSV/TSV/JSON/XLSX that detects metadata banners and cleans headers."""
    import pandas as pd

    ext = os.path.splitext(path)[1].lower()
    if ext in (".csv", ".tsv"):
        forced_sep = "\t" if ext == ".tsv" else None
        meta = _read_csv_metadata(path, forced_sep=forced_sep)
        hdr = meta["header_row"] if header_row is None else header_row
        df = pd.read_csv(
            path,
            encoding=meta["encoding"],
            sep=meta["sep"],
            header=hdr,
            on_bad_lines="skip",
        )
    elif ext == ".json":
        try:
            df = pd.read_json(path)
        except ValueError:
            df = pd.read_json(path, lines=True)
    elif ext == ".xls":
        raise ValueError("Legacy binary .xls is not supported in v1.2.0. Please convert to .xlsx, .csv, .tsv, or .json.")
    elif ext == ".xlsx":
        meta = _read_excel_metadata(path)
        hdr = meta["header_row"] if header_row is None else header_row
        sheet = meta["sheet_name"] if sheet_name is None else sheet_name
        df = pd.read_excel(path, sheet_name=sheet, header=hdr, engine="openpyxl")
    else:
        meta = _read_csv_metadata(path)
        hdr = meta["header_row"] if header_row is None else header_row
        df = pd.read_csv(
            path,
            encoding=meta["encoding"],
            sep=meta["sep"],
            header=hdr,
            on_bad_lines="skip",
        )

    # Drop completely empty rows/columns left over from report exports
    df = df.dropna(how="all")
    unnamed_empty = [
        c for c in df.columns
        if str(c).startswith("Unnamed:") and df[c].isna().all()
    ]
    if unnamed_empty:
        df = df.drop(columns=unnamed_empty)
    df.columns = _dedupe_columns(df.columns)
    return df


# Backwards-compatible alias
def load_dataframe(path: str):
    return load_dataset(path)


def inspect_dataset(path: str):
    try:
        ext = os.path.splitext(path)[1].lower()
        if ext == ".xls":
            print(json.dumps({"ok": False, "error": "Legacy .xls is not supported in v1.2.0. Convert to .xlsx, .csv, .tsv, or .json."}))
            sys.exit(1)
        meta = {}
        if ext in (".csv", ".tsv"):
            meta = _read_csv_metadata(path, forced_sep="\t" if ext == ".tsv" else None)
        elif ext == ".xlsx":
            meta = _read_excel_metadata(path)

        df = load_dataset(path)
        columns = []
        for col in df.columns:
            series = df[col]
            non_null = series.dropna()
            sample_vals = [str(v) for v in non_null.head(3).tolist()]
            col_info = {
                "name": str(col),
                "dtype": str(series.dtype),
                "nulls": int(series.isna().sum()),
                "unique": int(non_null.nunique()),
                "samples": sample_vals,
            }
            if str(series.dtype).startswith(("int", "float")) and len(non_null) > 0:
                col_info["min"] = round(float(non_null.min()), 4)
                col_info["max"] = round(float(non_null.max()), 4)
                col_info["mean"] = round(float(non_null.mean()), 4)
            columns.append(col_info)

        preview_df = df.head(8).fillna("")
        preview_rows = []
        for _, row in preview_df.iterrows():
            preview_rows.append([str(v) for v in row.tolist()])

        payload = {
            "ok": True,
            "fileName": os.path.basename(path),
            "rows": int(len(df)),
            "cols": int(len(df.columns)),
            "headerRow": int(meta.get("header_row", 0)),
            "sheetName": meta.get("sheet_name", ""),
            "sheets": meta.get("sheets", []),
            "encoding": meta.get("encoding", ""),
            "sep": meta.get("sep", ""),
            "rawPreview": meta.get("raw_preview", []) if meta.get("header_row", 0) > 0 else [],
            "columns": columns,
            "previewHeaders": [str(c) for c in df.columns],
            "previewRows": preview_rows,
        }
        print(json.dumps(payload, ensure_ascii=False))
    except Exception as exc:
        print(json.dumps({"ok": False, "error": str(exc)}))
        sys.exit(1)


def _format_keyerror_hint(exc: KeyError, exec_globals: dict) -> str:
    missing_key = str(exc.args[0]) if exc.args else str(exc)
    lines = [f"\n[Diagnostic hint] Column not found: {missing_key!r}"]
    found_any_df = False
    for name, val in exec_globals.items():
        if name.startswith("_"):
            continue
        cols_attr = getattr(val, "columns", None)
        if cols_attr is None:
            continue
        try:
            cols = [str(c) for c in list(cols_attr)]
        except Exception:
            continue
        if not cols:
            continue
        found_any_df = True
        lines.append(f"Available columns in `{name}` (exact names): {cols}")
        norm_missing = _clean_col_name(missing_key).lower()
        exact_ci = [c for c in cols if _clean_col_name(c).lower() == norm_missing]
        substr = [c for c in cols if norm_missing and (norm_missing in _clean_col_name(c).lower() or _clean_col_name(c).lower() in norm_missing)]
        close = difflib.get_close_matches(missing_key, cols, n=5, cutoff=0.4)
        suggestions = []
        for item in exact_ci + substr + close:
            if item not in suggestions:
                suggestions.append(item)
        if suggestions:
            lines.append(f"Closest matching columns in `{name}`: {suggestions}")
    if found_any_df:
        lines.append("Tip: Use `df = load_dataset('<filename>')` to auto-detect metadata header rows, encodings, and clean column whitespace/BOM.")
    return "\n".join(lines) + "\n"


def exec_script(script_path: str, workspace_dir: str, output_dir: str):
    os.environ["MPLBACKEND"] = "Agg"
    os.makedirs(output_dir, exist_ok=True)
    os.chdir(workspace_dir)
    runner_dir = os.path.dirname(os.path.abspath(__file__))
    if runner_dir not in sys.path:
        sys.path.insert(0, runner_dir)
    hotpatch_dir = os.environ.get("PYPULSE_HOTPATCH_DIR", "").strip()
    if hotpatch_dir and os.path.isdir(hotpatch_dir) and hotpatch_dir not in sys.path:
        sys.path.insert(0, hotpatch_dir)
    if workspace_dir not in sys.path:
        sys.path.insert(0, workspace_dir)

    chart_counter = [0]

    def save_active_figures():
        try:
            import matplotlib.pyplot as plt

            fignums = list(plt.get_fignums())
            for num in fignums:
                fig = plt.figure(num)
                if fig.get_axes():
                    chart_counter[0] += 1
                    out_file = os.path.join(output_dir, f"chart_{chart_counter[0]:02d}.png")
                    fig.savefig(out_file, dpi=150, bbox_inches="tight")
            plt.close("all")
        except ImportError:
            pass
        except Exception as err:
            print(f"[Plot capture warning: {err}]", file=sys.stderr)

    try:
        import matplotlib

        matplotlib.use("Agg", force=True)
        import matplotlib.pyplot as plt

        def intercepted_show(*args, **kwargs):
            save_active_figures()

        plt.show = intercepted_show
    except ImportError:
        pass

    with open(script_path, "r", encoding="utf-8") as fh:
        code = fh.read()

    try:
        import utility_analytics as _ua
        _analyze_fn = _ua.analyze_load_survey
    except Exception:
        _ua = None
        _analyze_fn = None

    exec_globals = {
        "__name__": "__main__",
        "__file__": script_path,
        "WORKSPACE_DIR": workspace_dir,
        "OUTPUT_DIR": output_dir,
        "load_dataset": load_dataset,
        "utility_analytics": _ua,
        "analyze_load_survey": _analyze_fn,
    }

    try:
        compiled = compile(code, script_path, "exec")
        exec(compiled, exec_globals)
        save_active_figures()
    except KeyError as exc:
        save_active_figures()
        traceback.print_exc(file=sys.stderr)
        sys.stderr.write(_format_keyerror_hint(exc, exec_globals))
        sys.exit(1)
    except Exception:
        save_active_figures()
        traceback.print_exc(file=sys.stderr)
        sys.exit(1)


def main():
    if len(sys.argv) < 3:
        print("Usage: python_runner.py [--inspect <file> | --exec <script> <workspace> <output>]", file=sys.stderr)
        sys.exit(2)

    mode = sys.argv[1]
    if mode == "--inspect":
        inspect_dataset(sys.argv[2])
    elif mode == "--exec" and len(sys.argv) >= 5:
        exec_script(sys.argv[2], sys.argv[3], sys.argv[4])
    else:
        print(f"Invalid arguments: {sys.argv}", file=sys.stderr)
        sys.exit(2)


if __name__ == "__main__":
    main()
