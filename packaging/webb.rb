class Webb < Formula
  desc "Read web pages and sites as Markdown, once or continuously"
  homepage "https://github.com/gotry-io/webb"
  version "@VERSION@"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/gotry-io/webb/releases/download/v@VERSION@/webb-darwin-arm64.tar.gz"
      sha256 "@DARWIN_ARM64@"
    end
    on_intel do
      url "https://github.com/gotry-io/webb/releases/download/v@VERSION@/webb-darwin-amd64.tar.gz"
      sha256 "@DARWIN_AMD64@"
    end
  end
  on_linux do
    on_arm do
      url "https://github.com/gotry-io/webb/releases/download/v@VERSION@/webb-linux-arm64.tar.gz"
      sha256 "@LINUX_ARM64@"
    end
    on_intel do
      url "https://github.com/gotry-io/webb/releases/download/v@VERSION@/webb-linux-amd64.tar.gz"
      sha256 "@LINUX_AMD64@"
    end
  end

  def install
    bin.install "webb"
  end

  service do
    run [opt_bin/"webb", "serve"]
    keep_alive true
    log_path var/"log/webb.log"
    error_log_path var/"log/webb.log"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/webb version")
  end
end
