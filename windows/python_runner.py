import json
import os
import sys
import traceback


def load_dataframe(path: str):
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
    if ext in (".xlsx", ".xls"):
        return pd.read_excel(path)
    return pd.read_csv(path)


def inspect_dataset(path: str):
    try:
        df = load_dataframe(path)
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
            "columns": columns,
            "previewHeaders": [str(c) for c in df.columns],
            "previewRows": preview_rows,
        }
        print(json.dumps(payload, ensure_ascii=False))
    except Exception as exc:
        print(json.dumps({"ok": False, "error": str(exc)}))
        sys.exit(1)


def exec_script(script_path: str, workspace_dir: str, output_dir: str):
    os.environ["MPLBACKEND"] = "Agg"
    os.makedirs(output_dir, exist_ok=True)
    os.chdir(workspace_dir)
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

    exec_globals = {
        "__name__": "__main__",
        "__file__": script_path,
        "WORKSPACE_DIR": workspace_dir,
        "OUTPUT_DIR": output_dir,
    }

    try:
        compiled = compile(code, script_path, "exec")
        exec(compiled, exec_globals)
        save_active_figures()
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
