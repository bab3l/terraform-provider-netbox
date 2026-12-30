# NetBox with the plugins that the provider supports. See docker-compose.plugins.yml.
ARG NETBOX_VERSION
FROM netboxcommunity/netbox:${NETBOX_VERSION}
COPY requirements.txt /tmp/requirements.txt
RUN /usr/local/bin/uv pip install --no-cache -r /tmp/requirements.txt
COPY plugins.py /etc/netbox/config/plugins.py
