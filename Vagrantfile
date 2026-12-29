# -*- mode: ruby -*-
# vi: set ft=ruby :

Vagrant.configure("2") do |config|
  # vagrant で立てる仮想マシンの名前
  config.vm.define "alma10" do |docker|
    # Vagrant Cloud (HCP Vagrant Registry) は 2026 年末で終了するので利用できない
    docker.vm.box = "almalinux/10"
    docker.vm.box_server_url = "https://vagrant.almalinux.org"
    # ホスト名は任意に設定する
    docker.vm.hostname = "odysseus.local"
    # IP アドレスは任意に設定する
    docker.vm.network "private_network", ip: "192.168.33.10"
    # ホストのファイルは必要に応じて同期する（ベースでは同期するものがないからコメントアウト）
    # config.vm.synced_folder "../data", "/vagrant_data"

    docker.vm.provider "virtualbox" do |vb|
      vb.cpus = 1
      vb.memory = "2048"
    end

    # Vagrant は EL10 の private_network にもゲートウェイ（192.168.33.1）を書き込む。
    # その先はインターネットに出られないので、こちらが優先になると、コンテナの中から
    # 名前解決もダウンロードもできなくなる。起動のたびに書き直されるので、毎回外す。
    docker.vm.provision "network", type: "shell", run: "always", inline: <<-SHELL
      set -euo pipefail
      # Vagrant が /tmp から移したファイルなので、SELinux のラベルを直さないと書き込めない
      restorecon /etc/NetworkManager/system-connections/eth1.nmconnection
      nmcli connection modify eth1 ipv4.gateway "" ipv4.never-default yes
      nmcli device reapply eth1
    SHELL

    docker.vm.provision "shell", inline: <<-SHELL
      # 途中で失敗したら、そこで止めて vagrant up をエラーにする
      set -euo pipefail

      sudo timedatectl set-timezone Asia/Tokyo

      # 公式 box は公開鍵認証のみ。sshd は最初に読んだ値を採用するため、
      # 本体と drop-in の両方でパスワード認証を有効にする
      sudo sed -i -E 's/^[[:space:]]*#?[[:space:]]*PasswordAuthentication.*/PasswordAuthentication yes/' /etc/ssh/sshd_config
      grep -q '^PasswordAuthentication yes' /etc/ssh/sshd_config || echo 'PasswordAuthentication yes' | sudo tee -a /etc/ssh/sshd_config >/dev/null
      sudo sed -i -E 's/^[[:space:]]*#?[[:space:]]*ChallengeResponseAuthentication.*/ChallengeResponseAuthentication yes/' /etc/ssh/sshd_config
      if [ -d /etc/ssh/sshd_config.d ]; then
        sudo sed -i -E 's/^[[:space:]]*#?[[:space:]]*PasswordAuthentication.*/PasswordAuthentication yes/' /etc/ssh/sshd_config.d/*.conf 2>/dev/null || true
        printf '%s\n' 'PasswordAuthentication yes' 'ChallengeResponseAuthentication yes' | sudo tee /etc/ssh/sshd_config.d/00-password-auth.conf >/dev/null
      fi
      echo 'vagrant:vagrant' | sudo chpasswd
      sudo passwd -u vagrant || true
      sudo sshd -t
      sudo systemctl reload sshd

      # swap メモリを有効化（2GiB）
      if ! swapon --show | grep -q '/swapfile'; then
        sudo fallocate -l 2G /swapfile || sudo dd if=/dev/zero of=/swapfile bs=1M count=2048
        sudo chmod 600 /swapfile
        sudo mkswap /swapfile
        sudo swapon /swapfile
      fi
      if ! grep -q '^/swapfile ' /etc/fstab; then
        echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab >/dev/null
      fi

      sudo dnf remove -y podman runc
      # AlmaLinux 10 / EL10 では Docker の bridge/NAT に xt_addrtype 等が必要。
      # 公式ボックスには入っていないので、実行中のカーネルと同じ版を入れる。
      # 版が違うと、新しいカーネルごと入って Docker が起動できず、再起動後は
      # Guest Additions（/vagrant の共有）も使えなくなる。
      # 通常のリポジトリには最新のマイナー版しか残らないので、vault も見る。
      kver="$(uname -r)"
      . /etc/os-release
      sudo dnf install -y \
        --repofrompath="alma-vault,https://vault.almalinux.org/${VERSION_ID}/BaseOS/$(uname -m)/os/" \
        --setopt=alma-vault.gpgcheck=1 \
        --setopt=alma-vault.gpgkey=file:///etc/pki/rpm-gpg/RPM-GPG-KEY-AlmaLinux-10 \
        --setopt=alma-vault.skip_if_unavailable=1 \
        "kernel-modules-extra-${kver}" "kernel-modules-extra-matched-${kver}"
      printf '%s\n' xt_addrtype br_netfilter ip_tables | sudo tee /etc/modules-load.d/docker.conf >/dev/null
      sudo modprobe xt_addrtype
      sudo modprobe br_netfilter
      sudo modprobe ip_tables
      sudo dnf install -y dnf-plugins-core
      sudo dnf config-manager --add-repo https://download.docker.com/linux/rhel/docker-ce.repo
      sudo dnf install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
      sudo systemctl enable --now docker
    SHELL
  end
end
