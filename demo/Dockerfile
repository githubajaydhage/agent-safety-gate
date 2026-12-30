FROM golang:1.27 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /shop ./demo/shop

FROM scratch
COPY --from=build /shop /shop
ENTRYPOINT ["/shop"]
