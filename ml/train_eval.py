#!/usr/bin/env python3
"""Offline experiment: can a trained model beat the k-NN predictor used by the Go job?

Reads the joined weather + energy history (CSV/TSV export, see ml/README.md),
trains several models on part of the days, scores them on days they have not
seen, and compares them with an exact Python replica of the Go k-NN
(modules/analytics/analytics.go: forecastFromSamples).

Two validation schemes are reported:
  1. chronological holdout - train on the older days, test on the newest ones
     (honest, but the test period is a different season than most of the training data)
  2. blocked K-fold - whole ISO weeks are held out together, so every season is
     tested and neighbouring days cannot leak between train and test

Caveat: the features are the *observed* weather of each day. In production the
model receives the *forecast*, so real-world errors will be somewhat larger.
"""
import argparse
import sys
from pathlib import Path

import numpy as np
import pandas as pd
from sklearn.ensemble import HistGradientBoostingRegressor, RandomForestRegressor
from sklearn.impute import SimpleImputer
from sklearn.inspection import permutation_importance
from sklearn.linear_model import RidgeCV
from sklearn.metrics import mean_absolute_error, mean_squared_error, r2_score
from sklearn.model_selection import GroupKFold
from sklearn.neighbors import KNeighborsRegressor
from sklearn.pipeline import make_pipeline
from sklearn.preprocessing import FunctionTransformer, StandardScaler

TARGET = "energy_kw"
BASE_FEATURES = ["cloudiness", "day_minutes"]
DETAIL_FEATURES = [
    "cloudiness_morning", "cloudiness_afternoon", "visibility_avg", "poor_weather_pct",
    "rain_hours_pct", "snow_hours_pct", "fog_hours_pct", "rain_mm", "snow_mm", "temp_avg",
]
OPTIONAL_FEATURES = ["uvi_avg"]  # only populated for recent days, off by default
ENGINEERED = ["cloud_ew_diff"]


# --------------------------------------------------------------------------- data
def load(path: Path) -> pd.DataFrame:
    first = path.read_text(encoding="utf-8").splitlines()[0]
    sep = "\t" if "\t" in first else ","
    df = pd.read_csv(path, sep=sep, na_values=["NULL", "\\N", ""], parse_dates=["reporting_date"])
    missing = [c for c in ["reporting_date", TARGET, *BASE_FEATURES] if c not in df.columns]
    if missing:
        sys.exit(f"Missing columns in {path}: {missing}")
    for col in DETAIL_FEATURES + OPTIONAL_FEATURES:
        if col not in df.columns:
            df[col] = np.nan
    keep = ["reporting_date", TARGET, *BASE_FEATURES, *DETAIL_FEATURES, *OPTIONAL_FEATURES]
    if "hourly_points" in df.columns:  # forecast export: keep for filtering
        keep.append("hourly_points")
    df = df[keep]
    return df.sort_values("reporting_date").reset_index(drop=True)


def clean(df: pd.DataFrame, min_hourly_points: int = 6) -> pd.DataFrame:
    """Drop broken NEP fallback zeros but keep genuine snow days with 0 kWh."""
    n0 = len(df)
    if "hourly_points" in df.columns:  # forecasts made late in the day are incomplete
        df = df[df["hourly_points"] >= min_hourly_points].drop(columns="hourly_points")
    df = df.dropna(subset=[TARGET, *BASE_FEATURES])
    snow = df["snow_hours_pct"].fillna(0) >= 50
    df = df[(df[TARGET] > 0) | snow].copy()
    df["cloud_ew_diff"] = df["cloudiness_morning"] - df["cloudiness_afternoon"]
    print(f"Rows: {n0} loaded, {len(df)} usable "
          f"({df['reporting_date'].min().date()} .. {df['reporting_date'].max().date()})")
    return df.reset_index(drop=True)


def select_features(df: pd.DataFrame, use_uvi: bool, max_missing: float) -> list:
    cands = BASE_FEATURES + DETAIL_FEATURES + ENGINEERED + (OPTIONAL_FEATURES if use_uvi else [])
    keep, dropped = [], []
    for c in cands:
        miss = df[c].isna().mean()
        (keep if miss <= max_missing else dropped).append((c, miss))
    print("Features used:", ", ".join(f"{c}({m:.0%} NULL)" if m else c for c, m in keep))
    if dropped:
        print("Dropped (too many NULLs - backfill weather to use them):",
              ", ".join(f"{c}({m:.0%})" for c, m in dropped))
    return [c for c, _ in keep]


# --------------------------------------------------------------------------- models
def select_cols(X, cols):
    return X[cols]


def sk_pipeline(feats, *steps):
    return make_pipeline(FunctionTransformer(select_cols, kw_args={"cols": feats}), *steps)


class GoKnn:
    """Exact replica of the Go predictor (PredictEnergy / forecastFromSamples)."""

    SCALES = {"cloudiness_morning": (20.0, 0.5), "cloudiness_afternoon": (20.0, 0.5),
              "poor_weather_pct": (25.0, 0.75), "visibility_avg": (2500.0, 0.5)}
    TOP_K = 15

    def fit(self, X, y):
        keep = np.asarray(y) > 0  # Go: WHERE energy_kw > 0
        self.X = X[keep].reset_index(drop=True)
        self.y = np.asarray(y)[keep]
        self.fallback = float(np.median(self.y))
        return self

    def _predict_one(self, t):
        d = self.X
        near = ((d["cloudiness"] - t["cloudiness"]).abs() <= 40) & \
               ((d["day_minutes"] - t["day_minutes"]).abs() <= 75)
        if not near.any():
            return self.fallback, self.fallback, self.fallback
        c = d[near]
        energy = self.y[near.to_numpy()]
        dist = ((c["cloudiness"] - t["cloudiness"]) / 15.0) ** 2 + \
               ((c["day_minutes"] - t["day_minutes"]) / 45.0) ** 2
        fw = np.full(len(c), 2.0)
        has_details = any(pd.notna(t[k]) and t[k] > 0 for k in self.SCALES)
        if has_details:
            for col, (scale, w) in self.SCALES.items():
                if pd.isna(t[col]) or (col == "visibility_avg" and t[col] <= 0):
                    continue
                ok = c[col].notna().to_numpy()
                diff = ((c[col] - t[col]) / scale) ** 2
                dist = dist + np.where(ok, w * diff, 0.0)
                fw = fw + np.where(ok, w, 0.0)
        # Go: dist2 = 2 * weightedDistSum / featureWeight (cloud and daylight weights are 1.0)
        dist2 = 2.0 * np.asarray(dist, dtype=float) / fw
        order = np.argsort(dist2)[: self.TOP_K]
        w = np.exp(-0.5 * dist2[order])
        e = energy[order]
        if w.sum() == 0:
            return self.fallback, self.fallback, self.fallback
        es = np.sort(e)
        n = len(es)
        return float((w * e).sum() / w.sum()), float(es[(n - 1) // 4]), float(es[(3 * (n - 1)) // 4])

    def predict_interval(self, X):
        rows = [self._predict_one(r) for _, r in X.iterrows()]
        return np.array(rows)  # columns: mean, p25, p75

    def predict(self, X):
        return self.predict_interval(X)[:, 0]


class SeasonalRatio:
    """energy = seasonal clear-sky envelope (90th percentile by daylight) x weather-driven ratio.

    Separating the season from the weather lets the model transfer to days whose
    season is thinly covered in a one-year history.
    """

    def __init__(self, feats, seed):
        gbm = dict(learning_rate=0.05, min_samples_leaf=8, early_stopping=False, random_state=seed)
        self.envelope = sk_pipeline(["day_minutes"], HistGradientBoostingRegressor(
            loss="quantile", quantile=0.9, max_depth=2, max_iter=150, **gbm))
        self.ratio = sk_pipeline(feats, HistGradientBoostingRegressor(max_depth=3, max_iter=300, **gbm))

    def _env(self, X):
        return np.maximum(self.envelope.predict(X), 0.5)

    def fit(self, X, y):
        self.envelope.fit(X, y)
        self.ratio.fit(X, np.asarray(y) / self._env(X))
        return self

    def predict(self, X):
        return self._env(X) * np.clip(self.ratio.predict(X), 0.0, 1.5)


def make_models(feats, seed):
    return {
        "go_knn (today)": GoKnn(),
        "seasonal_only": sk_pipeline(["day_minutes"], KNeighborsRegressor(n_neighbors=15)),
        "ridge": sk_pipeline(feats, SimpleImputer(strategy="median"), StandardScaler(),
                             RidgeCV(alphas=np.logspace(-2, 3, 20))),
        "random_forest": sk_pipeline(feats, SimpleImputer(strategy="median"),
                                     RandomForestRegressor(n_estimators=400, min_samples_leaf=3,
                                                           random_state=seed, n_jobs=-1)),
        "hist_gbm": sk_pipeline(feats, HistGradientBoostingRegressor(
            max_depth=3, learning_rate=0.05, max_iter=300, min_samples_leaf=8,
            early_stopping=False, random_state=seed)),
        "seasonal_ratio_gbm": SeasonalRatio(feats, seed),
    }


def quantile_model(feats, q, seed):
    return sk_pipeline(feats, HistGradientBoostingRegressor(
        loss="quantile", quantile=q, max_depth=3, learning_rate=0.05, max_iter=200,
        min_samples_leaf=8, early_stopping=False, random_state=seed))


# --------------------------------------------------------------------------- scoring
def metrics(y, p):
    mae = mean_absolute_error(y, p)
    return {"MAE": mae, "RMSE": mean_squared_error(y, p) ** 0.5, "R2": r2_score(y, p),
            "bias": float(np.mean(p - y)), "MAE%": 100 * mae / float(np.mean(y))}


def evaluate_split(df, train_idx, test_idx, feats, seed):
    all_cols = [c for c in df.columns if c not in ("reporting_date", TARGET)]
    X, y = df[all_cols], df[TARGET].to_numpy()
    Xtr, Xte, ytr, yte = X.iloc[train_idx], X.iloc[test_idx], y[train_idx], y[test_idx]
    preds, models = {}, {}
    for name, model in make_models(feats, seed).items():
        model.fit(Xtr, ytr)
        preds[name] = model.predict(Xte)
        models[name] = model
    # 50% prediction interval (p25-p75): Go k-NN vs gradient boosting quantiles
    lo_hi = {"go_knn (today)": models["go_knn (today)"].predict_interval(Xte)[:, 1:3]}
    lo = quantile_model(feats, 0.25, seed).fit(Xtr, ytr).predict(Xte)
    hi = quantile_model(feats, 0.75, seed).fit(Xtr, ytr).predict(Xte)
    lo_hi["hist_gbm quantiles"] = np.column_stack([np.minimum(lo, hi), np.maximum(lo, hi)])
    return yte, preds, lo_hi, models, Xte


def table(rows):
    out = pd.DataFrame(rows).T
    return out.round({"MAE": 2, "RMSE": 2, "R2": 3, "bias": 2, "MAE%": 1}).to_string()


def interval_table(yte, lo_hi):
    rows = {}
    for name, a in lo_hi.items():
        inside = (yte >= a[:, 0]) & (yte <= a[:, 1])
        rows[name] = {"coverage% (target 50)": 100 * inside.mean(), "mean width kWh": (a[:, 1] - a[:, 0]).mean()}
    return pd.DataFrame(rows).T.round(1).to_string()


# --------------------------------------------------------------------------- main
def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--data", type=Path, default=Path(__file__).parent / "data" / "history.tsv")
    ap.add_argument("--test-frac", type=float, default=0.2, help="newest share of days used as holdout")
    ap.add_argument("--folds", type=int, default=5, help="blocked K-fold splits (weeks held out together)")
    ap.add_argument("--max-missing", type=float, default=0.3, help="drop features with more NULL share than this")
    ap.add_argument("--use-uvi", action="store_true", help="also use uvi_avg (only filled for recent days)")
    ap.add_argument("--min-hourly-points", type=int, default=6,
                    help="forecast exports only: skip days whose forecast had fewer daytime hourly points")
    ap.add_argument("--seed", type=int, default=0)
    ap.add_argument("--out", type=Path, default=Path(__file__).parent / "out")
    args = ap.parse_args()

    df = clean(load(args.data), args.min_hourly_points)
    if len(df) < 60:
        sys.exit("Need at least ~60 usable days.")
    feats = select_features(df, args.use_uvi, args.max_missing)
    args.out.mkdir(parents=True, exist_ok=True)
    idx = np.arange(len(df))

    # 1) chronological holdout
    cut = int(len(df) * (1 - args.test_frac))
    yte, preds, lo_hi, models, Xte = evaluate_split(df, idx[:cut], idx[cut:], feats, args.seed)
    print(f"\n=== Chronological holdout: train {df['reporting_date'].iloc[0].date()}..{df['reporting_date'].iloc[cut-1].date()} "
          f"({cut} days), test {df['reporting_date'].iloc[cut].date()}..{df['reporting_date'].iloc[-1].date()} "
          f"({len(df)-cut} days, mean {yte.mean():.1f} kWh)")
    print(table({k: metrics(yte, v) for k, v in preds.items()}))
    print("\n50% interval:\n" + interval_table(yte, lo_hi))
    pd.DataFrame({"reporting_date": df["reporting_date"].iloc[cut:].dt.date, "actual": yte, **preds}) \
        .to_csv(args.out / "holdout_predictions.csv", index=False)

    imp_model = models["hist_gbm"]
    imp = permutation_importance(imp_model, Xte, yte, n_repeats=20, random_state=args.seed,
                                 scoring="neg_mean_absolute_error")
    imp_s = pd.Series(imp.importances_mean, index=Xte.columns).sort_values(ascending=False)
    print("\nPermutation importance of hist_gbm on holdout (MAE increase in kWh when shuffled):")
    print(imp_s[imp_s > 0].round(2).head(8).to_string())

    # 2) blocked K-fold by ISO week
    weeks = df["reporting_date"].dt.strftime("%G-%V")
    folds = min(args.folds, weeks.nunique())
    all_y, all_pred = [], {}
    for tr, te in GroupKFold(n_splits=folds).split(idx, groups=weeks):
        y_f, p_f, _, _, _ = evaluate_split(df, tr, te, feats, args.seed)
        all_y.append(y_f)
        for k, v in p_f.items():
            all_pred.setdefault(k, []).append(v)
    y_cv = np.concatenate(all_y)
    cv_pred = {k: np.concatenate(v) for k, v in all_pred.items()}
    print(f"\n=== Blocked {folds}-fold CV (whole weeks held out, all seasons tested, {len(y_cv)} days)")
    print(table({k: metrics(y_cv, v) for k, v in cv_pred.items()}))

    best = min(cv_pred, key=lambda k: metrics(y_cv, cv_pred[k])["MAE"])
    print(f"\nBest in CV by MAE: {best}")


if __name__ == "__main__":
    main()
