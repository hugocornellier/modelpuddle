FROM {base_image}
COPY --chown=10001:10001 challenge/ /work/
RUN chmod 755 /work/scripts/run-tests.sh && chown -R 10001:10001 /work
USER 10001:10001
WORKDIR /work/repo
