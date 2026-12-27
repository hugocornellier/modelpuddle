# frozen_string_literal: true

module Tidewell
  # The station's HTTP API.
  #
  #   POST /v1/readings          upload a batch (text/csv or text/plain)
  #   GET  /v1/status            counts since start-up
  #   GET  /v1/latest?gauge=ID   newest reading of one gauge
  #   GET  /v1/range?gauge=ID&from=T&to=T
  class IngestApp
    UPLOAD_TYPES = %w[text/csv text/plain].freeze
    MAX_RANGE_SECONDS = 7 * 24 * 3600

    attr_reader :store

    def initialize(store: Store.new)
      @store = store
      @router = Moorline::Router.new
      @router.post("/v1/readings") { |request| upload(request) }
      @router.get("/v1/status") { |_request| status }
      @router.get("/v1/latest") { |request| latest(request) }
      @router.get("/v1/range") { |request| range(request) }
    end

    def call(request)
      @router.call(request)
    end

    private

    def upload(request)
      unless UPLOAD_TYPES.include?(request.content_type)
        return Moorline::Response.text(415, "send text/csv\n")
      end

      readings = Readings.parse(request.body)
      added = @store.add_batch(readings)
      gauge = request.trailers["x-gauge-battery"]
      note = gauge ? " battery #{gauge}" : ""
      Moorline::Response.text(200, "accepted #{readings.size} new #{added}#{note}\n")
    rescue Readings::Invalid => error
      Moorline::Response.text(422, "#{error.message}\n")
    end

    def status
      Moorline::Response.text(200, "batches #{@store.batches}\nreadings #{@store.count}\ngauges #{@store.gauges.size}\n")
    end

    def latest(request)
      gauge = request.params["gauge"]
      return Moorline::Response.text(400, "gauge is required\n") if gauge.nil? || gauge.empty?

      reading = @store.latest(gauge)
      return Moorline::Response.text(404, "no readings for #{gauge}\n") unless reading

      Moorline::Response.text(200, "#{reading.to_line}\n")
    end

    def range(request)
      gauge, from, to = request.params.values_at("gauge", "from", "to")
      unless gauge && from&.match?(/\A\d+\z/) && to&.match?(/\A\d+\z/)
        return Moorline::Response.text(400, "gauge, from and to are required\n")
      end

      from = from.to_i
      to = to.to_i
      return Moorline::Response.text(400, "from is after to\n") if from > to
      return Moorline::Response.text(400, "range is over 7 days\n") if to - from > MAX_RANGE_SECONDS

      lines = @store.range(gauge, from, to).map(&:to_line)
      Moorline::Response.text(200, lines.map { |line| "#{line}\n" }.join)
    end
  end
end
