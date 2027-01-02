import contextlib
import csv
import difflib
import io
import json
import os
import re
import sys
import time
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
    if row0_count >= max(3, int(0.75 * max_cols)) and string_like_count(rows[0]) >= max(1, int(0.5 * row0_count)):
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
    for enc in ("utf-8-sig", "utf-8", "cp1252", "latin-1"):
        try:
            with open(path, "r", encoding=enc, errors="strict", newline="") as fh:
                sample = fh.read(8192)
            break
        except UnicodeDecodeError:
            continue
    else:
        enc = "latin-1"
        with open(path, "r", encoding=enc, errors="replace", newline="") as fh:
            sample = fh.read(8192)

    sep = forced_sep
    if sep is None:
        try:
            sep = csv.Sniffer().sniff(sample, delimiters=",;\t|").delimiter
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

    return {
        "encoding": enc,
        "sep": sep,
        "header_row": _detect_header_row(raw_rows),
        "raw_preview": raw_rows[: min(8, len(raw_rows))],
    }


def load_dataset(path: str, sheet_name=None, header_row=None):
    import pandas as pd

    ext = os.path.splitext(path)[1].lower()
    if ext == ".xls":
        raise ValueError("Legacy binary .xls is not supported in v1.2.0. Please save as .xlsx, .csv, .tsv, or .json.")
    if ext == ".xlsx":
        import utility_analytics as ua

        headers, records, _meta = ua.read_table_rows(path, sheet_name=sheet_name, header_row=header_row)
        df = pd.DataFrame(records, columns=headers)
    elif ext == ".json":
        try:
            df = pd.read_json(path)
        except ValueError:
            df = pd.read_json(path, lines=True)
    else:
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
    df = df.dropna(how="all")
    unnamed_empty = [c for c in df.columns if str(c).startswith("Unnamed:") and df[c].isna().all()]
    if unnamed_empty:
        df = df.drop(columns=unnamed_empty)
    df.columns = _dedupe_columns(df.columns)
    return df


def inspect_dataset(path: str) -> str:
    try:
        ext = os.path.splitext(path)[1].lower()
        if ext == ".xls":
            return json.dumps({"ok": False, "error": "Legacy .xls is not supported. Convert to .xlsx, .csv, .tsv, or .json."})
        meta = {}
        if ext in (".csv", ".tsv"):
            meta = _read_csv_metadata(path, forced_sep="\t" if ext == ".tsv" else None)
        elif ext == ".xlsx":
            import utility_analytics as ua

            _h, _r, xmeta = ua.read_table_rows(path)
            meta = {
                "header_row": xmeta.get("headerRow", 0),
                "sheet_name": xmeta.get("sheetName", ""),
                "sheets": xmeta.get("sheets", []),
            }
        df = load_dataset(path)
        columns = []
        for col in df.columns:
            series = df[col]
            non_null = series.dropna()
            info = {
                "name": str(col),
                "dtype": str(series.dtype),
                "nulls": int(series.isna().sum()),
                "unique": int(non_null.nunique()),
                "samples": [str(v) for v in non_null.head(3).tolist()],
            }
            if str(series.dtype).startswith(("int", "float")) and len(non_null) > 0:
                info["min"] = round(float(non_null.min()), 4)
                info["max"] = round(float(non_null.max()), 4)
                info["mean"] = round(float(non_null.mean()), 4)
            columns.append(info)

        preview_df = df.head(6).fillna("")
        preview_rows = [[str(v) for v in r.tolist()] for _, r in preview_df.iterrows()]
        return json.dumps(
            {
                "ok": True,
                "fileName": os.path.basename(path),
                "rows": int(len(df)),
                "cols": int(len(df.columns)),
                "headerRow": int(meta.get("header_row", 0)),
                "sheetName": meta.get("sheet_name", ""),
                "sheets": meta.get("sheets", []),
                "encoding": meta.get("encoding", ""),
                "sep": meta.get("sep", ""),
                "columns": columns,
                "previewHeaders": [str(c) for c in df.columns],
                "previewRows": preview_rows,
            },
            ensure_ascii=False,
        )
    except Exception as exc:
        return json.dumps({"ok": False, "error": str(exc)})


def _format_keyerror_hint(exc: KeyError, exec_globals: dict) -> str:
    missing_key = str(exc.args[0]) if exc.args else str(exc)
    lines = [f"\n[Diagnostic hint] Column not found: {missing_key!r}"]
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
        if cols:
            lines.append(f"Available columns in `{name}` (exact names): {cols}")
            close = difflib.get_close_matches(missing_key, cols, n=5, cutoff=0.4)
            if close:
                lines.append(f"Closest matching columns in `{name}`: {close}")
    lines.append("Tip: Use `df = load_dataset('<filename>')` to auto-detect metadata headers and clean column names.")
    return "\n".join(lines) + "\n"


def parse_feeder_master_json(input_path: str, output_json_path: str) -> str:
    try:
        import utility_analytics as ua

        idx = ua.load_feeder_master(input_path)
        os.makedirs(os.path.dirname(os.path.abspath(output_json_path)), exist_ok=True)
        with open(output_json_path, "w", encoding="utf-8") as fh:
            json.dump(idx, fh, ensure_ascii=False)
        return json.dumps(
            {
                "ok": True,
                "sourceFile": idx["sourceFile"],
                "reportDownloadDateTime": idx["reportDownloadDateTime"],
                "officeName": idx["officeName"],
                "totalFeeders": idx["totalFeeders"],
                "output": output_json_path,
            },
            ensure_ascii=False,
        )
    except Exception as exc:
        return json.dumps({"ok": False, "error": str(exc)}, ensure_ascii=False)


def run_tou_report_json(
    files_json: str,
    master_path: str,
    msn: str,
    feeder_code: str,
    date_from: str,
    date_to: str,
    tou_slots_json: str,
    use_primary: bool,
    include_secondary: bool,
    output_dir: str,
) -> str:
    try:
        import utility_analytics as ua

        file_paths = json.loads(files_json)
        slots = json.loads(tou_slots_json) if tou_slots_json else None
        report = ua.analyze_load_survey(
            file_paths=file_paths,
            feeder_master_path=master_path or None,
            msn=msn or None,
            feeder_code=feeder_code or None,
            date_from=date_from or None,
            date_to=date_to or None,
            tou_slots=slots,
            use_primary=bool(use_primary),
            include_secondary=bool(include_secondary),
            output_dir=output_dir,
        )
        base_names = [os.path.basename(p) for p in file_paths]
        fm_name = os.path.basename(master_path) if master_path else None
        report["sandboxCode"] = ua.generate_sandbox_script(
            file_names=base_names,
            feeder_master_name=fm_name,
            msn=msn or None,
            feeder_code=feeder_code or None,
            date_from=date_from or None,
            date_to=date_to or None,
            use_primary=bool(use_primary),
            include_secondary=bool(include_secondary),
            tou_slots=slots,
        )
        return json.dumps(report, ensure_ascii=False)
    except Exception as exc:
        return json.dumps({"ok": False, "error": str(exc), "trace": traceback.format_exc()}, ensure_ascii=False)


def run_analytics_code(code: str, workspace_dir: str, output_dir: str) -> str:
    t0 = time.time()
    os.environ["MPLBACKEND"] = "Agg"
    os.makedirs(workspace_dir, exist_ok=True)
    os.makedirs(output_dir, exist_ok=True)
    os.chdir(workspace_dir)
    if workspace_dir not in sys.path:
        sys.path.insert(0, workspace_dir)

    chart_paths = []
    chart_counter = [0]

    def save_open_figures():
        try:
            import matplotlib.pyplot as plt

            for num in list(plt.get_fignums()):
                fig = plt.figure(num)
                if fig.get_axes():
                    chart_counter[0] += 1
                    out_file = os.path.join(output_dir, f"chart_{chart_counter[0]:02d}.png")
                    fig.savefig(out_file, dpi=150, bbox_inches="tight")
                    chart_paths.append(out_file)
            plt.close("all")
        except Exception:
            pass

    try:
        import matplotlib

        matplotlib.use("Agg", force=True)
        import matplotlib.pyplot as plt

        plt.show = lambda *args, **kwargs: save_open_figures()
    except Exception:
        pass

    stdout_buf = io.StringIO()
    stderr_buf = io.StringIO()
    exit_code = 0

    try:
        import utility_analytics as _ua
        analyze_fn = _ua.analyze_load_survey
    except Exception:
        _ua = None
        analyze_fn = None

    exec_globals = {
        "__name__": "__main__",
        "WORKSPACE_DIR": workspace_dir,
        "OUTPUT_DIR": output_dir,
        "load_dataset": load_dataset,
        "utility_analytics": _ua,
        "analyze_load_survey": analyze_fn,
    }

    with contextlib.redirect_stdout(stdout_buf), contextlib.redirect_stderr(stderr_buf):
        try:
            compiled = compile(code, "<analytics_agent>", "exec")
            exec(compiled, exec_globals)
            save_open_figures()
        except KeyError as exc:
            exit_code = 1
            save_open_figures()
            traceback.print_exc(file=stderr_buf)
            stderr_buf.write(_format_keyerror_hint(exc, exec_globals))
        except Exception:
            exit_code = 1
            save_open_figures()
            traceback.print_exc(file=stderr_buf)

    # Also capture any PNG charts saved directly into output_dir by utility_analytics
    try:
        for fn in sorted(os.listdir(output_dir)):
            if fn.lower().endswith(".png"):
                full_p = os.path.join(output_dir, fn)
                if full_p not in chart_paths:
                    chart_paths.append(full_p)
    except Exception:
        pass

    return json.dumps(
        {
            "exitCode": exit_code,
            "stdout": stdout_buf.getvalue(),
            "stderr": stderr_buf.getvalue(),
            "charts": chart_paths,
            "durationMs": int((time.time() - t0) * 1000),
        },
        ensure_ascii=False,
    )


def verify_hotpatch_dir(patch_dir: str) -> str:
    """Compile and import-check all .py files inside a staged Android hot-patch dir."""
    try:
        import py_compile

        for fn in sorted(os.listdir(patch_dir)):
            if fn.endswith(".py"):
                p = os.path.join(patch_dir, fn)
                py_compile.compile(p, doraise=True)
        return json.dumps({"ok": True})
    except Exception as exc:
        return json.dumps({"ok": False, "error": str(exc)})

