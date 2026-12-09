# typed: false
# frozen_string_literal: true

# Generated for each release by AgentBell's tools/formula from packaging/homebrew/agentbell.rb.tmpl.
# Edit the template in github.com/astro05/AgentBell, not this file.
class Agentbell < Formula
  desc "Plays a sound when your AI coding agent is done, waiting or stopped"
  homepage "https://github.com/astro05/AgentBell"
  version "1.2.3"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/astro05/AgentBell/releases/download/v1.2.3/agentbell_darwin_arm64.tar.gz"
      sha256 "2222222222222222222222222222222222222222222222222222222222222222"
    end
    on_intel do
      url "https://github.com/astro05/AgentBell/releases/download/v1.2.3/agentbell_darwin_amd64.tar.gz"
      sha256 "1111111111111111111111111111111111111111111111111111111111111111"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/astro05/AgentBell/releases/download/v1.2.3/agentbell_linux_arm64.tar.gz"
      sha256 "4444444444444444444444444444444444444444444444444444444444444444"
    end
    on_intel do
      url "https://github.com/astro05/AgentBell/releases/download/v1.2.3/agentbell_linux_amd64.tar.gz"
      sha256 "3333333333333333333333333333333333333333333333333333333333333333"
    end
  end

  def install
    bin.install "agentbell"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/agentbell version")
  end
end
