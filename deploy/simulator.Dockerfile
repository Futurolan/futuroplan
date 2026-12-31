# The binary is built by `make sim-image`. Nothing to download.
FROM scratch
COPY futuroplan-sim /simulator
# A new volume mounted on /data takes the owner of this directory.
COPY --chown=10001:10001 --chmod=700 data /data
ENTRYPOINT ["/simulator"]
CMD ["serve"]
