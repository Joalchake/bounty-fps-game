FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod *.go ./
COPY web/index.html web/app.js web/scene.js web/yard.css web/*.json ./web/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bounty-yard . && mkdir /data

FROM scratch
COPY --from=build /bounty-yard /bounty-yard
COPY --from=build --chown=10001:10001 /data /data
USER 10001:10001
ENV YARD_DATA_DIR=/data PORT=10000
EXPOSE 10000
ENTRYPOINT ["/bounty-yard", "-bind", "0.0.0.0", "-no-open"]
