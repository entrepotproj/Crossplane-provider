# The provider runs the Entrepot Terraform provider in-process, so the image
# holds only the controller binary: no Terraform CLI or provider plugin.
# Go cross-compiles on the build platform; nothing runs under emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS build
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X github.com/entrepotproj/crossplane-provider/internal/version.Version=${VERSION}" \
      -o /out/provider ./cmd/provider

FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.source="https://github.com/entrepotproj/crossplane-provider" \
      org.opencontainers.image.description="Crossplane provider for Entrepot" \
      org.opencontainers.image.licenses="Apache-2.0"
COPY --from=build /out/provider /usr/local/bin/provider
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/provider"]
