# frozen_string_literal: true

module Moorline
  # Glues a Connection to an application for one client. The socket loop
  # calls #receive with each read and writes back the responses it returns.
  #
  #   session = Moorline::Session.new(app)
  #   while (data = socket.readpartial(16_384))
  #     session.receive(data).each { |response| socket.write(response.to_s) }
  #     break if session.closed?
  #   end
  class Session
    attr_reader :connection

    def initialize(app, limits: Limits.new, log: nil)
      @app = app
      @connection = Connection.new(limits: limits)
      @log = log
      @closed = false
    end

    def closed?
      @closed
    end

    # Returns the responses for every request completed by this read.
    def receive(data)
      return [] if @closed

      responses = []
      request = @connection.feed(data)
      while request
        response = dispatch(request)
        responses << response
        if response.close? || !request.keep_alive?
          response.close!
          @closed = true
          break
        end
        request = @connection.feed("")
      end
      responses
    rescue Error => error
      @log&.call("rejected request: #{error.class.name.split('::').last}: #{error.message}")
      @closed = true
      responses << Response.for_error(error)
    end

    # The client closed its side.
    def finish
      @connection.finish unless @closed
      @closed = true
      []
    rescue Error => error
      @log&.call("rejected request: #{error.message}")
      [Response.for_error(error)]
    end

    private

    def dispatch(request)
      @app.call(request)
    rescue Error
      raise
    rescue StandardError => error
      @log&.call("handler failed: #{error.class}: #{error.message}")
      Response.text(500, "internal error\n").close!
    end
  end
end
