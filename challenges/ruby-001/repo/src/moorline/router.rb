# frozen_string_literal: true

module Moorline
  # Maps method and exact path to a handler. A handler takes a Request and
  # returns a Response. Unknown paths get 404, known paths with another
  # method get 405 with an Allow header.
  class Router
    def initialize
      @routes = Hash.new { |hash, path| hash[path] = {} }
    end

    def get(path, &handler)
      add("GET", path, handler)
      add("HEAD", path, handler)
    end

    def post(path, &handler)
      add("POST", path, handler)
    end

    def put(path, &handler)
      add("PUT", path, handler)
    end

    def call(request)
      methods = @routes.fetch(request.path, nil)
      return Response.text(404, "no such endpoint\n") unless methods

      handler = methods[request.method]
      unless handler
        return Response.text(405, "method not allowed\n", "Allow" => methods.keys.sort.join(", "))
      end

      response = handler.call(request)
      request.method == "HEAD" ? Response.new(response.status).tap { |head| copy_headers(response, head) } : response
    end

    private

    def add(method, path, handler)
      raise ArgumentError, "path must start with /" unless path.start_with?("/")
      raise ArgumentError, "a handler is required" unless handler

      @routes[path][method] = handler
    end

    def copy_headers(from, to)
      from.headers.each { |name, value| to.headers.add(name, value) }
    end
  end
end
