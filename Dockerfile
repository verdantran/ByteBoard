FROM node:21 as build
WORKDIR /usr/src/app
RUN apt-get update && apt-get install -y curl tar && rm -rf /var/lib/apt/lists/*

ARG TARGETPLATFORM
RUN case "${TARGETPLATFORM}" in \
         "linux/amd64") \
           curl -L https://github.com/tidbyt/pixlet/releases/download/v0.29.1/pixlet_0.29.1_linux_amd64.tar.gz | tar -xz -C /usr/src/app ;; \
         "linux/arm64") \
           curl -L https://github.com/tidbyt/pixlet/releases/download/v0.29.1/pixlet_0.29.1_linux_arm64.tar.gz | tar -xz -C /usr/src/app ;; \
         *) echo "Unsupported platform: ${TARGETPLATFORM}" && exit 1 ;; \
    esac
COPY package*.json ./
RUN yarn install --frozen-lockfile --production
COPY . .

FROM node:21 as final
WORKDIR /usr/src/app
COPY --from=build /usr/src/app .
ENV PATH="/usr/local/bin:${PATH}"

RUN chmod +x pixlet && mv pixlet /usr/local/bin/ && \
    addgroup --system appgroup && adduser --system --disabled-login --ingroup appgroup appuser && \
    mkdir /usr/src/app/output && \
    chown -R appuser:appgroup /usr/src/app && \
    chmod -R u+rwx /usr/src/app

USER appuser

EXPOSE 3000
CMD [ "node", "app.js" ]
