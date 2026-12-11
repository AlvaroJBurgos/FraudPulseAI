FROM public.ecr.aws/docker/library/golang:1.26.11-alpine AS go-build
WORKDIR /src
COPY fraud-detection/go.mod fraud-detection/go.sum ./
RUN go mod download
COPY fraud-detection/*.go ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/fraud-detection .

FROM public.ecr.aws/docker/library/alpine:3.23 AS fraud-detection
COPY --from=go-build /out/fraud-detection /usr/local/bin/fraud-detection
USER 10001:10001
ENV FRAUD_LISTEN_ADDR=0.0.0.0:8080
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/fraud-detection"]

FROM public.ecr.aws/docker/library/maven:3.9-eclipse-temurin-21 AS java-build
WORKDIR /src
COPY action-processor/pom.xml ./
COPY action-processor/src ./src
RUN mvn -B -ntp package

FROM public.ecr.aws/docker/library/eclipse-temurin:21-jre-noble AS action-processor
WORKDIR /app
RUN mkdir -p /data && chown 10001:10001 /data
COPY --from=java-build /src/target/action-processor-0.1.0-SNAPSHOT.jar ./app.jar
USER 10001:10001
ENV SERVER_ADDRESS=0.0.0.0 FRAUD_DB_PATH=/data/fraudpulse.sqlite
EXPOSE 8081
ENTRYPOINT ["java", "-jar", "/app/app.jar"]

FROM public.ecr.aws/docker/library/python:3.14.2-slim AS python-base
WORKDIR /app
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
COPY model/requirements.txt ./model/
RUN pip install --no-cache-dir -r model/requirements.txt
COPY model/generate_transactions.py model/train_decision_tree.py ./model/

FROM python-base AS model-build
COPY --from=go-build /out/fraud-detection /usr/local/bin/fraud-detection
COPY model/data/synthetic_transactions.jsonl ./model/data/
RUN python model/train_decision_tree.py --export-boosting --go-scorer /usr/local/bin/fraud-detection

FROM python-base AS scorer
COPY model/serve_gradient_boosting.py ./model/
COPY --from=model-build /app/model/.artifacts/gradient-boosting.joblib ./model/.artifacts/
USER 10001:10001
EXPOSE 8082
CMD ["python", "model/serve_gradient_boosting.py", "--host", "0.0.0.0"]
