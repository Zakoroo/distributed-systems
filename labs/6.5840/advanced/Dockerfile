FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY src/ ./
RUN go build -o /out/mrcoordinator ./main/mrcoordinator.go \
    && go build -o /out/mrworker ./main/mrworker.go \
    && go build -buildmode=plugin -o /out/wc.so ./mrapps/wc.go \
    && mkdir /out/inputs \
    && cp main/pg-*.txt /out/inputs/

FROM debian:bookworm-slim
WORKDIR /app
COPY --from=build /out/ /app/
ENV MR_MODE=distributed
