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


def load_dataset(path: str, header_row=None):
    import pandas as pd

    ext = os.path.splitext(path)[1].lower()
    if ext == ".json":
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
        meta = {}
        if ext in (".csv", ".tsv"):
            meta = _read_csv_metadata(path, forced_sep="\t" if ext == ".tsv" else None)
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

    exec_globals = {
        "__name__": "__main__",
        "WORKSPACE_DIR": workspace_dir,
        "OUTPUT_DIR": output_dir,
        "load_dataset": load_dataset,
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
