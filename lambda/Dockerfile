FROM golang:1.20-alpine AS build
WORKDIR /src
COPY . .
RUN apk add --no-cache git ca-certificates && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags='-s -w' -o bootstrap main.go

FROM public.ecr.aws/lambda/provided:al2
COPY --from=build /src/bootstrap /bootstrap
RUN chmod +x /bootstrap
CMD ["/bootstrap"]
