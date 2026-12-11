import argparse
import json
import os
import shutil
import subprocess
from dataclasses import dataclass
from pathlib import Path
from tempfile import TemporaryDirectory

from joblib import dump
from sklearn.ensemble import HistGradientBoostingClassifier, RandomForestClassifier
from sklearn.metrics import confusion_matrix, roc_curve
from sklearn.tree import DecisionTreeClassifier

from generate_transactions import DEFAULT_OUTPUT


PROJECT_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_BOOSTING_ARTIFACT = PROJECT_ROOT / "model" / ".artifacts" / "gradient-boosting.joblib"


@dataclass(frozen=True)
class Results:
    fraud_caught: int
    fraud_total: int
    legitimate_blocked: int
    legitimate_total: int


def load_splits(path: Path) -> dict[str, list[dict]]:
    splits = {"train": [], "validation": [], "test": []}
    seen_ids = set()
    with path.open(encoding="utf-8") as dataset:
        for number, line in enumerate(dataset, start=1):
            row = json.loads(line)
            if row["split"] not in splits or type(row["isFraud"]) is not bool:
                raise ValueError(f"Invalid split or fraud label on line {number}")
            transaction_id = row["transaction"]["transactionId"]
            if transaction_id in seen_ids:
                raise ValueError(f"Duplicate transaction ID on line {number}")
            seen_ids.add(transaction_id)
            splits[row["split"]].append(row)

    for name, rows in splits.items():
        if {row["isFraud"] for row in rows} != {False, True}:
            raise ValueError(f"The {name} split needs both legitimate and fraud rows")
    return splits


def transaction_features(tx: dict) -> list[int | bool]:
    return [
        tx["amountCents"],
        tx["billingCountry"] != tx["purchaseCountry"],
        tx["newDevice"],
    ]


def model_inputs(rows: list[dict]) -> tuple[list[list[int | bool]], list[bool]]:
    features = [transaction_features(row["transaction"]) for row in rows]
    labels = [row["isFraud"] for row in rows]
    return features, labels


def score_go_rules(rows: list[dict], go_scorer: Path | None = None) -> list[bool]:
    if go_scorer is None:
        go_name = "go.exe" if os.name == "nt" else "go"
        portable_go = PROJECT_ROOT / ".tools" / "go" / "bin" / go_name
        go = str(portable_go) if portable_go.is_file() else shutil.which("go")
        if go is None:
            raise RuntimeError("Make Go 1.26 or later available on PATH or under .tools/go")
        command = [go, "run", ".", "score-jsonl"]
        work_directory = PROJECT_ROOT / "fraud-detection"
    else:
        command = [str(go_scorer.resolve()), "score-jsonl"]
        work_directory = PROJECT_ROOT

    payload = "".join(json.dumps(row["transaction"]) + "\n" for row in rows)
    process = subprocess.run(
        command,
        cwd=work_directory,
        input=payload,
        stdout=subprocess.PIPE,
        encoding="utf-8",
        check=True,
    )
    decisions = [json.loads(line) for line in process.stdout.splitlines()]
    expected_ids = [row["transaction"]["transactionId"] for row in rows]
    if [decision["transactionId"] for decision in decisions] != expected_ids:
        raise RuntimeError("Go returned decisions that do not match the requested rows")
    if any(decision["outcome"] not in {"APPROVE", "BLOCK"} for decision in decisions):
        raise RuntimeError("Go returned an unknown outcome")
    return [decision["outcome"] == "BLOCK" for decision in decisions]


def evaluate(labels, blocked) -> Results:
    tn, fp, fn, tp = confusion_matrix(labels, blocked, labels=[False, True]).ravel().tolist()
    return Results(
        fraud_caught=tp,
        fraud_total=tp + fn,
        legitimate_blocked=fp,
        legitimate_total=tn + fp,
    )


def choose_threshold(labels, scores, false_positive_limit: float) -> float:
    false_positive_rates, recalls, thresholds = roc_curve(
        labels, scores, pos_label=True, drop_intermediate=False
    )
    eligible = [
        index for index, rate in enumerate(false_positive_rates)
        if rate <= false_positive_limit
    ]
    best = max(
        eligible,
        key=lambda index: (recalls[index], -false_positive_rates[index], thresholds[index]),
    )
    return float(thresholds[best])


def count_and_rate(count: int, total: int) -> str:
    return f"{count}/{total} ({count / total:.1%})"


def print_comparison(title: str, results: list[tuple[str, Results]]) -> None:
    print(f"\n{title}")
    print(f"{'Scorer':<18} {'Fraud caught (recall)':>22} {'Legitimate blocked':>22}")
    for name, result in results:
        recall = count_and_rate(result.fraud_caught, result.fraud_total)
        false_positive_rate = count_and_rate(result.legitimate_blocked, result.legitimate_total)
        print(f"{name:<18} {recall:>22} {false_positive_rate:>22}")


def main() -> None:
    parser = argparse.ArgumentParser(description="Compare trained fraud models with the Go rules.")
    parser.add_argument(
        "--dataset", type=Path, default=DEFAULT_OUTPUT, help="Generated JSON Lines dataset"
    )
    parser.add_argument("--include-forest", action="store_true", help="Include a random forest")
    parser.add_argument("--include-boosting", action="store_true", help="Include gradient boosting")
    parser.add_argument("--export-boosting", action="store_true", help="Save gradient boosting for local scoring")
    parser.add_argument("--go-scorer", type=Path, help="Prebuilt Go service executable for the rule baseline")
    args = parser.parse_args()
    splits = load_splits(args.dataset)

    models: list[
        tuple[str, DecisionTreeClassifier | RandomForestClassifier | HistGradientBoostingClassifier]
    ] = [
        ("Decision tree", DecisionTreeClassifier(max_depth=3, min_samples_leaf=30, random_state=42))
    ]
    if args.include_forest:
        models.append(
            (
                "Random forest",
                RandomForestClassifier(
                    n_estimators=200, max_depth=6, min_samples_leaf=30, random_state=42
                ),
            )
        )
    if args.include_boosting or args.export_boosting:
        models.append(
            (
                "Gradient boosting",
                HistGradientBoostingClassifier(
                    max_iter=100,
                    max_leaf_nodes=7,
                    min_samples_leaf=30,
                    early_stopping=False,
                    random_state=42,
                ),
            )
        )

    train_features, train_labels = model_inputs(splits["train"])
    validation_features, validation_labels = model_inputs(splits["validation"])
    rule_validation = evaluate(validation_labels, score_go_rules(splits["validation"], args.go_scorer))
    false_positive_limit = rule_validation.legitimate_blocked / rule_validation.legitimate_total
    limit = count_and_rate(rule_validation.legitimate_blocked, rule_validation.legitimate_total)
    print(f"Training set has {len(train_labels):,} synthetic transactions.")
    print(f"The Go rules set the validation limit at {limit} legitimate purchases blocked.")

    validation_results = [("Go rules", rule_validation)]
    fitted_models = []
    for name, model in models:
        model.fit(train_features, train_labels)
        fraud_column = model.classes_.tolist().index(True)
        validation_scores = model.predict_proba(validation_features)[:, fraud_column]
        threshold = choose_threshold(validation_labels, validation_scores, false_positive_limit)
        result = evaluate(validation_labels, validation_scores >= threshold)
        validation_results.append((name, result))
        fitted_models.append((name, model, fraud_column, threshold))
        print(f"{name} uses a blocking cutoff of {threshold} selected on validation.")

    print_comparison(
        f"Validation set ({len(validation_labels):,} synthetic transactions)",
        validation_results,
    )

    test_features, test_labels = model_inputs(splits["test"])
    rule_test = evaluate(test_labels, score_go_rules(splits["test"], args.go_scorer))
    test_results = [("Go rules", rule_test)]
    for name, model, fraud_column, threshold in fitted_models:
        test_scores = model.predict_proba(test_features)[:, fraud_column]
        test_results.append((name, evaluate(test_labels, test_scores >= threshold)))
    print_comparison(f"Held-out test set ({len(test_labels):,} synthetic transactions)", test_results)

    if args.export_boosting:
        model, threshold = next(
            (model, threshold) for _, model, _, threshold in fitted_models
            if isinstance(model, HistGradientBoostingClassifier)
        )
        path = DEFAULT_BOOSTING_ARTIFACT
        path.parent.mkdir(parents=True, exist_ok=True)
        with TemporaryDirectory(dir=path.parent) as directory:
            temporary_path = Path(directory) / path.name
            dump({"model": model, "threshold": threshold}, temporary_path)
            temporary_path.replace(path)
        print(f"Saved the gradient boosting model and validation cutoff to {path}.")


if __name__ == "__main__":
    try:
        main()
    except (KeyError, OSError, ValueError, RuntimeError, subprocess.CalledProcessError) as error:
        raise SystemExit(f"Comparison failed. {error}") from None
