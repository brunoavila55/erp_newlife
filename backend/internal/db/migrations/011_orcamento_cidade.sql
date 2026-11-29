-- Cidade do orçamento: define o endereço do cabeçalho da proposta (um por cidade
-- nas configurações do comercial). Os orçamentos antigos herdam a cidade do vendedor.
alter table quotes add column city_id bigint references cities(id);
create index on quotes (city_id);

update quotes q set city_id = u.city_id
from users u
where u.id = q.seller_id and q.city_id is null and u.city_id is not null;
