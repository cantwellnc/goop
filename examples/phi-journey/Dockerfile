FROM golang:1.25 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/journeyd ./cmd/journeyd

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/journeyd /journeyd
USER 65532:65532
ENTRYPOINT ["/journeyd"]
