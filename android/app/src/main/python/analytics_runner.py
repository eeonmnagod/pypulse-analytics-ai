import contextlib
import io
import json
import os
import sys
import time
import traceback


def _load_df(path: str):
    import pandas as pd

    ext = os.path.splitext(path)[1].lower()
    if ext == ".csv":
        return pd.read_csv(path)
    if ext == ".tsv":
        return pd.read_csv(path, sep="\t")
    if ext == ".json":
        try:
            return pd.read_json(path)
        except ValueError:
            return pd.read_json(path, lines=True)
    return pd.read_csv(path)


def inspect_dataset(path: str) -> str:
    try:
        df = _load_df(path)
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
                "columns": columns,
                "previewHeaders": [str(c) for c in df.columns],
                "previewRows": preview_rows,
            },
            ensure_ascii=False,
        )
    except Exception as exc:
        return json.dumps({"ok": False, "error": str(exc)})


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
    }

    with contextlib.redirect_stdout(stdout_buf), contextlib.redirect_stderr(stderr_buf):
        try:
            compiled = compile(code, "<analytics_agent>", "exec")
            exec(compiled, exec_globals)
            save_open_figures()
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
