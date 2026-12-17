# frozen_string_literal: true

# Stand-in for the `grpc` gem (lib/gitlab/git/base_error.rb requires it): only the
# error classes GitLab's include code rescues by name. The oracle's fake repository
# never raises them.
module GRPC
  class BadStatus < StandardError
    def initialize(details = '', *)
      super(details)
    end
  end

  %i[InvalidArgument DeadlineExceeded NotFound Internal Unavailable ResourceExhausted
     FailedPrecondition PermissionDenied Unauthenticated Cancelled Unknown AlreadyExists
     Aborted OutOfRange Unimplemented DataLoss].each do |name|
    const_set(name, Class.new(BadStatus))
  end

  module Core
    StatusCodes = Module.new
  end
end
