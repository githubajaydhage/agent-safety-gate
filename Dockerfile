FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
COPY go.mod *.go ./
ARG TARGETARCH
RUN CGO_ENABLED=0 GOARCH=$TARGETARCH go build -trimpath -ldflags='-s -w' -o /agent-gate .

FROM scratch
COPY --from=build /agent-gate /agent-gate
USER 65532:65532
ENTRYPOINT ["/agent-gate"]
